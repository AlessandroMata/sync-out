import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertTriangle, ArrowDown, ArrowUp, Plus, RefreshCw, Save, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { Button } from "../../components/ui/Button";
import { Card } from "../../components/ui/Card";
import { Input } from "../../components/ui/Input";
import { Select } from "../../components/ui/Select";
import { ToastContainer } from "../../components/ui/Toast";
import { useToast } from "../../hooks/useToast";
import { useI18n } from "../../i18n";
import { formatApiErrorMessage } from "../../lib/error-message";
import {
  type DestAction,
  type DestRule,
  type DestRulesResponse,
  getDestRules,
  listRecentBlocks,
  putDestRules,
} from "./api";

type EditableRule = DestRule & { portsText: string };

function toEditable(rule: DestRule): EditableRule {
  return { ...rule, portsText: rule.portas.join(", ") };
}

function parsePorts(text: string): number[] {
  return text
    .split(/[\s,;]+/)
    .map((item) => item.trim())
    .filter(Boolean)
    .map(Number);
}

export function FirewallPage() {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const { toasts, showToast, dismissToast } = useToast();
  const [rules, setRules] = useState<EditableRule[]>([]);
  const [defaultAction, setDefaultAction] = useState<DestAction>("pool");
  const [dirty, setDirty] = useState(false);

  const rulesQuery = useQuery({ queryKey: ["dest-rules"], queryFn: getDestRules });
  const blocksQuery = useQuery({
    queryKey: ["dest-rules-blocks"],
    queryFn: listRecentBlocks,
    refetchInterval: 5000,
  });

  useEffect(() => {
    if (rulesQuery.data && !dirty) {
      setRules(rulesQuery.data.regras.map(toEditable));
      setDefaultAction(rulesQuery.data.acao_padrao);
    }
  }, [rulesQuery.data, dirty]);

  const saveMutation = useMutation({
    mutationFn: (input: DestRulesResponse) => putDestRules(input),
    onSuccess: (data) => {
      queryClient.setQueryData(["dest-rules"], data);
      setDirty(false);
      showToast("success", t("Regras de firewall salvas"));
    },
    onError: (error) => showToast("error", formatApiErrorMessage(error, t)),
  });

  const update = (index: number, patch: Partial<EditableRule>) => {
    setRules((current) => current.map((rule, i) => (i === index ? { ...rule, ...patch } : rule)));
    setDirty(true);
  };

  const move = (index: number, delta: number) => {
    const target = index + delta;
    if (target < 0 || target >= rules.length) {
      return;
    }
    setRules((current) => {
      const next = [...current];
      [next[index], next[target]] = [next[target], next[index]];
      return next;
    });
    setDirty(true);
  };

  const addRule = () => {
    setRules((current) => [
      ...current,
      { id: "", ordem: current.length, destino: "", portas: [], acao: "pool", descricao: "", acertos: 0, portsText: "" },
    ]);
    setDirty(true);
  };

  const removeRule = (index: number) => {
    setRules((current) => current.filter((_, i) => i !== index));
    setDirty(true);
  };

  const handleSave = () => {
    const regras = rules.map((rule, index) => ({
      id: rule.id,
      ordem: index,
      destino: rule.destino.trim(),
      portas: parsePorts(rule.portsText),
      acao: rule.acao,
      descricao: rule.descricao,
    }));
    if (regras.some((rule) => !rule.destino)) {
      showToast("error", t("O destino não pode ser vazio"));
      return;
    }
    if (regras.some((rule) => rule.portas.some((p) => !Number.isInteger(p) || p < 1 || p > 65535))) {
      showToast("error", t("A porta deve ser um inteiro entre 1 e 65535"));
      return;
    }
    saveMutation.mutate({ acao_padrao: defaultAction, regras });
  };

  const actionOptions = (
    <>
      <option value="pool">{t("Pool")}</option>
      <option value="direto">{t("Direto")}</option>
      <option value="bloquear">{t("Bloquear")}</option>
    </>
  );
  const blocks = blocksQuery.data ?? [];

  return (
    <section className="platform-page">
      <header className="module-header">
        <div>
          <h2>{t("Firewall")}</h2>
          <p className="module-description">{t("Define por host e porta de destino: usar o pool, conectar direto ou bloquear (sem interceptar TLS).")}</p>
        </div>
      </header>

      <ToastContainer toasts={toasts} onDismiss={dismissToast} />

      <Card className="platform-cards-container">
        <div className="list-card-header">
          <div>
            <h3>{t("Regras de destino")}</h3>
            <p>{t("Avaliadas em ordem; a primeira que casar vale. Sem match, vale a ação padrão.")}</p>
          </div>
          <div className="endpoint-toolbar-actions">
            <label className="field-label" htmlFor="fw-default-action">
              {t("Ação padrão")}
            </label>
            <Select
              id="fw-default-action"
              value={defaultAction}
              onChange={(event) => {
                setDefaultAction(event.target.value as DestAction);
                setDirty(true);
              }}
            >
              {actionOptions}
            </Select>
            <Button variant="secondary" size="sm" onClick={addRule}>
              <Plus size={16} />
              {t("Nova regra")}
            </Button>
            <Button size="sm" onClick={handleSave} disabled={!dirty || saveMutation.isPending}>
              <Save size={16} />
              {t("Salvar")}
            </Button>
          </div>
        </div>

        {rulesQuery.isError ? (
          <div className="callout callout-error">
            <AlertTriangle size={14} />
            <span>{formatApiErrorMessage(rulesQuery.error, t)}</span>
          </div>
        ) : null}

        <div className="data-table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>#</th>
                <th>{t("Destino (curinga / IP / CIDR)")}</th>
                <th>{t("Porta")}</th>
                <th>{t("Ação")}</th>
                <th>{t("Descrição")}</th>
                <th>{t("Acertos")}</th>
                <th aria-label={t("Ações")} />
              </tr>
            </thead>
            <tbody>
              {rules.length === 0 ? (
                <tr>
                  <td colSpan={7} className="muted">
                    {t("Nenhuma regra")}
                  </td>
                </tr>
              ) : null}
              {rules.map((rule, index) => (
                <tr key={rule.id || `new-${index}`}>
                  <td>{index + 1}</td>
                  <td>
                    <Input
                      value={rule.destino}
                      placeholder="*.tjba.jus.br"
                      onChange={(event) => update(index, { destino: event.target.value })}
                    />
                  </td>
                  <td>
                    <Input
                      value={rule.portsText}
                      placeholder="443"
                      onChange={(event) => update(index, { portsText: event.target.value })}
                    />
                  </td>
                  <td>
                    <Select
                      value={rule.acao}
                      onChange={(event) => update(index, { acao: event.target.value as DestAction })}
                    >
                      {actionOptions}
                    </Select>
                  </td>
                  <td>
                    <Input
                      value={rule.descricao}
                      onChange={(event) => update(index, { descricao: event.target.value })}
                    />
                  </td>
                  <td>{rule.acertos ?? 0}</td>
                  <td>
                    <div className="subscriptions-row-actions">
                      <Button variant="ghost" size="sm" onClick={() => move(index, -1)} disabled={index === 0} aria-label={t("Subir")}>
                        <ArrowUp size={14} />
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => move(index, 1)}
                        disabled={index === rules.length - 1}
                        aria-label={t("Descer")}
                      >
                        <ArrowDown size={14} />
                      </Button>
                      <Button variant="ghost" size="sm" onClick={() => removeRule(index)} aria-label={t("Excluir regra")}>
                        <Trash2 size={14} />
                      </Button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>

      <Card className="platform-cards-container">
        <div className="list-card-header">
          <div>
            <h3>{t("Bloqueios recentes")}</h3>
            <p>{t("Últimas 200 decisões de bloqueio (só em memória, zeradas ao reiniciar).")}</p>
          </div>
          <Button variant="secondary" size="sm" onClick={() => void blocksQuery.refetch()} disabled={blocksQuery.isFetching}>
            <RefreshCw size={16} className={blocksQuery.isFetching ? "spin" : undefined} />
            {t("Atualizar")}
          </Button>
        </div>
        <div className="data-table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>{t("Horário")}</th>
                <th>{t("Host")}</th>
                <th>{t("Porta")}</th>
                <th>{t("Origem")}</th>
              </tr>
            </thead>
            <tbody>
              {blocks.length === 0 ? (
                <tr>
                  <td colSpan={4} className="muted">
                    {t("Nenhum bloqueio registrado")}
                  </td>
                </tr>
              ) : null}
              {blocks.map((block, index) => (
                <tr key={`${block.hora}-${index}`}>
                  <td>{new Date(block.hora).toLocaleString()}</td>
                  <td>{block.host}</td>
                  <td>{block.porta}</td>
                  <td>{block.origem}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>
    </section>
  );
}
