import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertTriangle, Download, Plus, Scale, Upload } from "lucide-react";
import { useMemo, useState } from "react";
import { Badge } from "../../components/ui/Badge";
import { Button } from "../../components/ui/Button";
import { Card } from "../../components/ui/Card";
import { Input } from "../../components/ui/Input";
import { ToastContainer } from "../../components/ui/Toast";
import { useToast } from "../../hooks/useToast";
import { useI18n } from "../../i18n";
import { type ConfigDiff, type Divergencia, aplicarCentral, fmtSegundos, getCentral, getConfigYaml, listTribunais, putConfigYaml, tribunaisErrorMessage } from "./api";
import { NomeTribunal, foldText, tribunalLabel, tribunalSearchText } from "./nome";
import { formatCountdown, useNow } from "./countdown";
import { NovoTribunalWizard } from "./NovoTribunalWizard";
import { TribunalDrawer } from "./TribunalDrawer";
import { Textarea } from "../../components/ui/Textarea";
import "./tribunais.css";

type ImportDialogProps = {
  onClose: () => void;
  onApplied: () => void;
  notify: (tone: "success" | "error", text: string) => void;
};

function ImportYamlDialog({ onClose, onApplied, notify }: ImportDialogProps) {
  const { t } = useI18n();
  const [text, setText] = useState("");
  const [diff, setDiff] = useState<ConfigDiff | null>(null);
  const [checked, setChecked] = useState("");

  const check = useMutation({
    mutationFn: (yaml: string) => putConfigYaml(yaml, true),
    onSuccess: (d, yaml) => {
      setDiff(d);
      setChecked(yaml);
    },
    onError: (e) => {
      setDiff(null);
      notify("error", tribunaisErrorMessage(e));
    },
  });
  const apply = useMutation({
    mutationFn: (yaml: string) => putConfigYaml(yaml, false),
    onSuccess: () => {
      notify("success", t("Configuração importada"));
      onApplied();
      onClose();
    },
    onError: (e) => notify("error", tribunaisErrorMessage(e)),
  });

  const list = (label: string, items: string[]) =>
    items.length > 0 ? (
      <li>
        {label}: {items.join(", ")}
      </li>
    ) : null;
  const nothing = diff && !diff.padrao_alterado && !diff.adicionados.length && !diff.removidos.length && !diff.alterados.length;

  return (
    <div className="drawer-overlay" role="dialog" aria-modal="true" onClick={onClose}>
      <Card className="drawer-panel trib-dialog" onClick={(event) => event.stopPropagation()}>
        <div className="drawer-header">
          <div>
            <h3>{t("Importar YAML")}</h3>
            <p>{t("Veja o diff (dry run) antes de aplicar.")}</p>
          </div>
        </div>
        <input
          type="file"
          accept=".yaml,.yml,text/yaml"
          onChange={async (event) => {
            const file = event.target.files?.[0];
            if (file) {
              setText(await file.text());
              setDiff(null);
            }
          }}
        />
        <Textarea
          className="trib-yaml"
          value={text}
          onChange={(event) => {
            setText(event.target.value);
            setDiff(null);
          }}
          placeholder="padrao:\n  vagas_por_ip: 1\ntribunais: []"
        />
        {diff ? (
          <div className="trib-confirm">
            <h4>{t("Prévia do diff")}</h4>
            {nothing ? (
              <p>{t("Sem diferenças")}</p>
            ) : (
              <ul className="trib-diff">
                {diff.padrao_alterado ? <li>{t("Limites padrão alterados")}</li> : null}
                {list(t("Adicionados"), diff.adicionados)}
                {list(t("Alterados"), diff.alterados)}
                {list(t("Removidos"), diff.removidos)}
              </ul>
            )}
          </div>
        ) : null}
        <div className="endpoint-toolbar-actions" style={{ marginTop: 12 }}>
          <Button variant="ghost" onClick={onClose}>
            {t("Cancelar")}
          </Button>
          <Button variant="secondary" disabled={!text.trim() || check.isPending} onClick={() => check.mutate(text)}>
            {t("Ver diff")}
          </Button>
          <Button disabled={!diff || checked !== text || apply.isPending} onClick={() => apply.mutate(text)}>
            {t("Aplicar")}
          </Button>
        </div>
      </Card>
    </div>
  );
}

export function TribunaisPage() {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const { toasts, showToast, dismissToast } = useToast();
  const now = useNow();
  const [search, setSearch] = useState("");
  const [onlyProblems, setOnlyProblems] = useState(false);
  const [selected, setSelected] = useState<string | null>(null);
  const [wizard, setWizard] = useState(false);
  const [importing, setImporting] = useState(false);
  const [onlyDiverg, setOnlyDiverg] = useState(false);
  const [importMotivo, setImportMotivo] = useState("");

  const query = useQuery({ queryKey: ["tribunais"], queryFn: listTribunais, refetchInterval: 5000 });
  const central = useQuery({ queryKey: ["tribunais-central"], queryFn: getCentral, refetchInterval: 30_000, retry: false });
  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ["tribunais-central"] });
    return queryClient.invalidateQueries({ queryKey: ["tribunais"] });
  };
  const divergencias = useMemo(() => {
    const map = new Map<string, Divergencia[]>();
    (central.data?.divergencias ?? []).forEach((d) => map.set(d.chave, [...(map.get(d.chave) ?? []), d]));
    return map;
  }, [central.data]);
  const importar = useMutation({
    mutationFn: (chave: string) => aplicarCentral(chave, importMotivo.trim()),
    onSuccess: () => {
      showToast("success", t("Configuração da central aplicada"));
      void refresh();
    },
    onError: (e) => showToast("error", tribunaisErrorMessage(e)),
  });

  const items = useMemo(() => {
    const term = foldText(search.trim());
    return (query.data ?? []).filter((item) => {
      if (onlyDiverg && !divergencias.has(item.chave)) {
        return false;
      }
      if (onlyProblems && !(item.ativo && (item.saidas_elegiveis === 0 || item.bloqueios.length > 0))) {
        return false;
      }
      return !term || `${tribunalSearchText(item.chave, item.tribunal)} ${foldText(`${item.rotulo} ${item.hosts.join(" ")}`)}`.includes(term);
    });
  }, [query.data, search, onlyProblems, onlyDiverg, divergencias]);

  const exportYaml = async () => {
    try {
      const url = URL.createObjectURL(new Blob([await getConfigYaml()], { type: "application/yaml" }));
      const a = document.createElement("a");
      a.href = url;
      a.download = "tribunais.yaml";
      a.click();
      URL.revokeObjectURL(url);
    } catch (e) {
      showToast("error", tribunaisErrorMessage(e));
    }
  };

  const selectedItem = (query.data ?? []).find((item) => item.chave === selected);

  return (
    <section className="platform-page">
      <header className="module-header">
        <div>
          <h2>
            <Scale size={20} /> {t("Tribunais")}
          </h2>
          <p className="module-description">{t("Limites, saídas elegíveis, uso e bloqueios por chave de tribunal.")}</p>
          {central.data ? (
            <div className="trib-badges">
              <Badge variant={central.data.ultimo_erro ? "warning" : "info"}>
                {t("Versão central")} {central.data.versao || "-"}
              </Badge>
              <span className="trib-sub">
                {t("Última leitura")}: {central.data.recebido_em ? new Date(central.data.recebido_em).toLocaleString() : "-"}
              </span>
              {central.data.ultimo_erro ? (
                <Badge variant="danger" title={central.data.ultimo_erro}>
                  {t("Falha ao ler a central")}: {central.data.ultimo_erro}
                </Badge>
              ) : null}
            </div>
          ) : null}
        </div>
        <div className="trib-toolbar">
          <Input placeholder={t("Buscar chave, rótulo ou host")} value={search} onChange={(event) => setSearch(event.target.value)} />
          <label className="trib-check">
            <input type="checkbox" checked={onlyProblems} onChange={(event) => setOnlyProblems(event.target.checked)} />
            {t("Só com problema")}
          </label>
          <label className="trib-check">
            <input type="checkbox" checked={onlyDiverg} onChange={(event) => setOnlyDiverg(event.target.checked)} />
            {t("Só com divergência")}
          </label>
          <Button variant="secondary" size="sm" onClick={() => setImporting(true)}>
            <Upload size={16} />
            {t("Importar YAML")}
          </Button>
          <Button variant="secondary" size="sm" onClick={exportYaml}>
            <Download size={16} />
            {t("Exportar YAML")}
          </Button>
          <Button size="sm" onClick={() => setWizard(true)}>
            <Plus size={16} />
            {t("Novo tribunal")}
          </Button>
        </div>
      </header>

      <ToastContainer toasts={toasts} onDismiss={dismissToast} />

      <Card className="platform-cards-container">
        {query.isError ? (
          <div className="callout callout-error">
            <AlertTriangle size={14} />
            <span>{tribunaisErrorMessage(query.error)}</span>
          </div>
        ) : null}
        <div className="data-table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>{t("Rótulo / chave")}</th>
                <th>{t("Tipos aceitos")}</th>
                <th>{t("Vagas por IP")}</th>
                <th>{t("Intervalo")}</th>
                <th>{t("Teto diário")}</th>
                <th>{t("Saídas elegíveis")}</th>
                <th>{t("Uso")}</th>
                <th>{t("Bloqueios")}</th>
              </tr>
            </thead>
            <tbody>
              {items.map((item) => {
                const onlyResidential = item.tipos_aceitos.length === 1 && item.tipos_aceitos[0] === "residencial";
                return (
                  <tr key={item.chave} className="trib-row" onClick={() => setSelected(item.chave)}>
                    <td>
                      <strong title={item.rotulo}>
                        {tribunalLabel(item.chave, item.tribunal) === item.chave ? item.rotulo || item.chave : tribunalLabel(item.chave, item.tribunal)}
                      </strong>
                      {!item.ativo ? <Badge variant="muted"> {t("Desativado")}</Badge> : null}
                      {divergencias.has(item.chave) ? (
                        <span
                          className="trib-diverge-icon"
                          title={`${t("Divergente da central")}: ${(divergencias.get(item.chave) ?? []).map((d) => d.campo).join(", ")}`}
                        >
                          <AlertTriangle size={14} />
                        </span>
                      ) : null}
                      <div className="trib-sub">{item.chave}</div>
                    </td>
                    <td>
                      <div className="trib-badges">
                        {item.tipos_aceitos.length === 0 ? <Badge variant="muted">{t("Qualquer tipo")}</Badge> : null}
                        {onlyResidential ? <Badge variant="accent">{t("Só residencial")}</Badge> : null}
                        {!onlyResidential ? item.tipos_aceitos.map((tipo) => <Badge key={tipo}>{tipo}</Badge>) : null}
                      </div>
                    </td>
                    <td>{item.limites.vagas_por_ip}</td>
                    <td>{fmtSegundos(item.limites.intervalo_s)}</td>
                    <td>{item.limites.teto_diario_por_ip || t("Sem teto")}</td>
                    <td>
                      <Badge variant={item.saidas_elegiveis === 0 ? "danger" : "success"}>
                        {t("{{count}} disponíveis", { count: item.saidas_elegiveis })}
                      </Badge>
                    </td>
                    <td>
                      {item.ocupacao.ativas} / {item.ocupacao.total}
                    </td>
                    <td>
                      {item.bloqueios.length === 0 ? "—" : null}
                      {item.bloqueios.map((b) => (
                        <span key={b.saida} className="trib-bloq" title={b.motivo}>
                          {b.saida_tag || b.saida.slice(0, 8)} · {formatCountdown(b.ate, now)}
                        </span>
                      ))}
                    </td>
                  </tr>
                );
              })}
              {items.length === 0 ? (
                <tr>
                  <td colSpan={8}>{query.isLoading ? t("Carregando...") : t("Nenhum tribunal encontrado")}</td>
                </tr>
              ) : null}
            </tbody>
          </table>
        </div>
      </Card>

      {central.data && central.data.so_no_central.length > 0 ? (
        <Card className="platform-cards-container">
          <h4>{t("Só na central")}</h4>
          <Input placeholder={t("Motivo (obrigatório)")} value={importMotivo} onChange={(event) => setImportMotivo(event.target.value)} />
          <ul>
            {central.data.so_no_central.map((chave) => (
              <li key={chave} style={{ margin: "6px 0" }}>
                <NomeTribunal chave={chave} tribunal={central.data.tribunais.find((c) => c.chave === chave)?.tribunal} />{" "}
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={importar.isPending}
                  onClick={() => (importMotivo.trim() ? importar.mutate(chave) : showToast("error", t("Informe o motivo")))}
                >
                  {t("Importar da central")}
                </Button>
              </li>
            ))}
          </ul>
        </Card>
      ) : null}

      {selectedItem ? (
        <TribunalDrawer
          key={selectedItem.chave}
          tribunal={selectedItem}
          central={central.data?.tribunais.find((c) => c.chave === selectedItem.chave)}
          divergencias={divergencias.get(selectedItem.chave) ?? []}
          now={now}
          onClose={() => setSelected(null)}
          onChanged={refresh}
          notify={showToast}
        />
      ) : null}
      {wizard ? <NovoTribunalWizard onClose={() => setWizard(false)} onCreated={refresh} notify={showToast} /> : null}
      {importing ? <ImportYamlDialog onClose={() => setImporting(false)} onApplied={refresh} notify={showToast} /> : null}
    </section>
  );
}
