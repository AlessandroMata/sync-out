import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertTriangle, ChevronDown, ChevronRight, RefreshCw, Unlock, X } from "lucide-react";
import { Fragment, useEffect, useMemo, useState, type FormEvent } from "react";
import { Badge } from "../../components/ui/Badge";
import { Button } from "../../components/ui/Button";
import { Card } from "../../components/ui/Card";
import { Select } from "../../components/ui/Select";
import { Textarea } from "../../components/ui/Textarea";
import { ToastContainer } from "../../components/ui/Toast";
import { useToast } from "../../hooks/useToast";
import { useI18n } from "../../i18n";
import { formatApiErrorMessage } from "../../lib/error-message";
import { NomeTribunal, tribunalLabel } from "../tribunais/nome";
import { type BlacklistItem, getBlacklist, liberarBloqueio } from "./api";

const REFETCH_MS = 15_000;

function pad(n: number): string {
  return String(n).padStart(2, "0");
}

function formatRemaining(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  return h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`;
}

function formatTime(iso: string): string {
  return iso ? new Date(iso).toLocaleString() : "—";
}

function uniqueSorted(values: string[]): string[] {
  return [...new Set(values.filter(Boolean))].sort();
}

export function BlacklistPage() {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const { toasts, showToast, dismissToast } = useToast();
  const [now, setNow] = useState(() => Date.now());
  const [chave, setChave] = useState("");
  const [motivo, setMotivo] = useState("");
  const [tipo, setTipo] = useState("");
  const [expanded, setExpanded] = useState<Set<number>>(new Set());
  const [target, setTarget] = useState<BlacklistItem | null>(null);
  const [motivoLiberacao, setMotivoLiberacao] = useState("");

  // Contagem regressiva ao vivo: só o relógio local anda; os dados vêm a cada 15 s.
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(id);
  }, []);

  const query = useQuery({ queryKey: ["blacklist"], queryFn: getBlacklist, refetchInterval: REFETCH_MS });
  const items = useMemo(() => query.data?.items ?? [], [query.data]);
  const semSaida = useMemo(() => new Set(query.data?.resumo.chaves_sem_saida ?? []), [query.data]);

  const chaves = useMemo(() => {
    const labels = new Map<string, string>();
    items.forEach((item) => labels.set(item.chave, tribunalLabel(item.chave, item.tribunal)));
    return [...labels.entries()].sort((a, b) => a[0].localeCompare(b[0]));
  }, [items]);
  const motivos = useMemo(() => uniqueSorted(items.map((item) => item.motivo)), [items]);
  const tipos = useMemo(() => uniqueSorted(items.map((item) => item.tipo)), [items]);

  const visible = items.filter(
    (item) => (!chave || item.chave === chave) && (!motivo || item.motivo === motivo) && (!tipo || item.tipo === tipo),
  );

  const liberarMutation = useMutation({
    mutationFn: ({ id, motivo: reason }: { id: number; motivo: string }) => liberarBloqueio(id, reason),
    onSuccess: async () => {
      showToast("success", t("Bloqueio liberado"));
      setTarget(null);
      setMotivoLiberacao("");
      await queryClient.invalidateQueries({ queryKey: ["blacklist"] });
    },
    onError: (error) => showToast("error", formatApiErrorMessage(error, t)),
  });

  const toggle = (id: number) =>
    setExpanded((current) => {
      const next = new Set(current);
      if (!next.delete(id)) {
        next.add(id);
      }
      return next;
    });

  const closeModal = () => {
    setTarget(null);
    setMotivoLiberacao("");
  };

  const submitLiberar = (event: FormEvent) => {
    event.preventDefault();
    const reason = motivoLiberacao.trim();
    if (!target) {
      return;
    }
    if (!reason) {
      showToast("error", t("O motivo da liberação é obrigatório"));
      return;
    }
    liberarMutation.mutate({ id: target.id, motivo: reason });
  };

  const resumo = query.data?.resumo;

  return (
    <section className="platform-page">
      <header className="module-header">
        <div>
          <h2>{t("Blacklist")}</h2>
          <p className="module-description">
            {resumo
              ? t("{{ips}} IPs barrados em {{tribunais}} tribunais", { ips: resumo.ips_barrados, tribunais: resumo.tribunais })
              : t("Carregando blacklist...")}
          </p>
        </div>
        <Button variant="secondary" size="sm" onClick={() => void query.refetch()} disabled={query.isFetching}>
          <RefreshCw size={16} className={query.isFetching ? "spin" : undefined} />
          {t("Atualizar")}
        </Button>
      </header>

      <ToastContainer toasts={toasts} onDismiss={dismissToast} />

      <Card className="platform-cards-container">
        <div className="list-card-header">
          <div>
            <h3>{t("Saídas barradas")}</h3>
            <p>{t("IPs de saída barrados por tribunal; o tempo restante conta regressivamente ao vivo no navegador.")}</p>
          </div>
          <div className="endpoint-toolbar-actions">
            <Select aria-label={t("Tribunais")} value={chave} onChange={(event) => setChave(event.target.value)}>
              <option value="">{t("Todos os tribunais")}</option>
              {chaves.map(([key, label]) => (
                <option key={key} value={key}>
                  {label || key}
                </option>
              ))}
            </Select>
            <Select aria-label={t("Motivo")} value={motivo} onChange={(event) => setMotivo(event.target.value)}>
              <option value="">{t("Todos os motivos")}</option>
              {motivos.map((value) => (
                <option key={value} value={value}>
                  {value}
                </option>
              ))}
            </Select>
            <Select aria-label={t("Tipo")} value={tipo} onChange={(event) => setTipo(event.target.value)}>
              <option value="">{t("Todos os tipos")}</option>
              {tipos.map((value) => (
                <option key={value} value={value}>
                  {value}
                </option>
              ))}
            </Select>
          </div>
        </div>

        {query.isError ? (
          <div className="callout callout-error">
            <AlertTriangle size={14} />
            <span>{formatApiErrorMessage(query.error, t)}</span>
          </div>
        ) : null}

        <div className="data-table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th aria-label={t("Evidência")} />
                <th>IP</th>
                <th>{t("Saída")}</th>
                <th>{t("Tipo")}</th>
                <th>{t("Tribunais")}</th>
                <th>{t("Motivo")}</th>
                <th>{t("Origem")}</th>
                <th>{t("Início")}</th>
                <th>{t("Fim")}</th>
                <th>{t("Tempo restante")}</th>
                <th>{t("Vezes em 7 dias")}</th>
                <th aria-label={t("Ações")} />
              </tr>
            </thead>
            <tbody>
              {visible.length === 0 ? (
                <tr>
                  <td colSpan={12} className="muted">
                    {query.isLoading ? t("Carregando blacklist...") : t("Nenhuma saída barrada")}
                  </td>
                </tr>
              ) : null}
              {visible.map((item) => {
                const open = expanded.has(item.id);
                const danger = semSaida.has(item.chave);
                const remaining = Date.parse(item.fim) - now;
                return (
                  <Fragment key={item.id}>
                    <tr className={danger ? "blacklist-row-danger" : undefined}>
                      <td>
                        <Button
                          variant="ghost"
                          size="sm"
                          onClick={() => toggle(item.id)}
                          aria-expanded={open}
                          aria-label={open ? t("Ocultar evidência") : t("Mostrar evidência")}
                        >
                          {open ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
                        </Button>
                      </td>
                      <td>{item.ip || "—"}</td>
                      <td title={item.saida}>{item.saida_tag || item.saida}</td>
                      <td>{item.tipo || "—"}</td>
                      <td>
                        <div>
                          <NomeTribunal chave={item.chave} tribunal={item.tribunal} />
                        </div>
                        <div className="muted">{item.rotulo}</div>
                        {danger ? (
                          <Badge variant="danger" title={t("Todas as saídas elegíveis deste tribunal estão barradas")}>
                            {t("sem saída")}
                          </Badge>
                        ) : null}
                      </td>
                      <td>{item.motivo || "—"}</td>
                      <td>{item.origem}</td>
                      <td>{formatTime(item.inicio)}</td>
                      <td>{formatTime(item.fim)}</td>
                      <td>
                        <strong>{formatRemaining(remaining)}</strong>
                      </td>
                      <td>{item.vezes_7d}</td>
                      <td>
                        <Button variant="secondary" size="sm" onClick={() => setTarget(item)}>
                          <Unlock size={14} />
                          {t("Liberar agora")}
                        </Button>
                      </td>
                    </tr>
                    {open ? (
                      <tr className={danger ? "blacklist-row-danger" : undefined}>
                        <td />
                        <td colSpan={11}>
                          <strong>{t("Evidência")}: </strong>
                          {item.evidencia ? <span style={{ whiteSpace: "pre-wrap" }}>{item.evidencia}</span> : <span className="muted">{t("Sem evidência")}</span>}
                        </td>
                      </tr>
                    ) : null}
                  </Fragment>
                );
              })}
            </tbody>
          </table>
        </div>
      </Card>

      {target ? (
        <div className="modal-overlay" role="dialog" aria-modal="true" aria-label={t("Liberar agora")}>
          <Card className="modal-card">
            <div className="modal-header">
              <h3>{t("Liberar agora")}</h3>
              <Button variant="ghost" size="sm" onClick={closeModal} aria-label={t("Fechar")}>
                <X size={16} />
              </Button>
            </div>
            <form className="form-grid single-column" onSubmit={submitLiberar}>
              <p>
                {target.ip || target.saida_tag} · {target.chave}
              </p>
              <div className="field-group">
                <label className="field-label" htmlFor="blacklist-liberar-motivo">
                  {t("Motivo da liberação")}
                </label>
                <Textarea
                  id="blacklist-liberar-motivo"
                  rows={3}
                  required
                  value={motivoLiberacao}
                  onChange={(event) => setMotivoLiberacao(event.target.value)}
                />
              </div>
              <div className="detail-actions" style={{ justifyContent: "flex-end" }}>
                <Button type="submit" disabled={liberarMutation.isPending || !motivoLiberacao.trim()}>
                  {t("Confirmar liberação")}
                </Button>
                <Button variant="secondary" onClick={closeModal}>
                  {t("Cancelar")}
                </Button>
              </div>
            </form>
          </Card>
        </div>
      ) : null}
    </section>
  );
}
