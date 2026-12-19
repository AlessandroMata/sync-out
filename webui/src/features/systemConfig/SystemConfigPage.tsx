import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertTriangle, RefreshCw, RotateCcw, Save, Sparkles } from "lucide-react";
import { useMemo, useState } from "react";
import { Badge } from "../../components/ui/Badge";
import { Button } from "../../components/ui/Button";
import { Card } from "../../components/ui/Card";
import { Input } from "../../components/ui/Input";
import { Switch } from "../../components/ui/Switch";
import { Textarea } from "../../components/ui/Textarea";
import { ToastContainer } from "../../components/ui/Toast";
import { useToast } from "../../hooks/useToast";
import { t as translate, useI18n } from "../../i18n";
import { formatApiErrorMessage } from "../../lib/error-message";
import { getEnvConfig, patchSystemConfig, getSystemConfig, getDefaultSystemConfig } from "./api";
import type { RuntimeConfig, RuntimeConfigPatch } from "./types";

type RuntimeConfigForm = {
  request_log_enabled: boolean;
  reverse_proxy_log_detail_enabled: boolean;
  reverse_proxy_log_req_headers_max_bytes: string;
  reverse_proxy_log_req_body_max_bytes: string;
  reverse_proxy_log_resp_headers_max_bytes: string;
  reverse_proxy_log_resp_body_max_bytes: string;
  max_consecutive_failures: string;
  max_latency_test_interval: string;
  max_authority_latency_test_interval: string;
  max_egress_test_interval: string;
  latency_test_url: string;
  latency_authorities_raw: string;
  p2c_latency_window: string;
  latency_decay_window: string;
  cache_flush_interval: string;
  cache_flush_dirty_threshold: string;
};

const EDITABLE_FIELDS: Array<keyof RuntimeConfig> = [
  "request_log_enabled",
  "reverse_proxy_log_detail_enabled",
  "reverse_proxy_log_req_headers_max_bytes",
  "reverse_proxy_log_req_body_max_bytes",
  "reverse_proxy_log_resp_headers_max_bytes",
  "reverse_proxy_log_resp_body_max_bytes",
  "max_consecutive_failures",
  "max_latency_test_interval",
  "max_authority_latency_test_interval",
  "max_egress_test_interval",
  "latency_test_url",
  "latency_authorities",
  "p2c_latency_window",
  "latency_decay_window",
  "cache_flush_interval",
  "cache_flush_dirty_threshold",
];

const FIELD_LABELS: Record<keyof RuntimeConfig, string> = {
  request_log_enabled: "Ativar logs de requisição",
  reverse_proxy_log_detail_enabled: "Registrar logs detalhados do proxy reverso",
  reverse_proxy_log_req_headers_max_bytes: "Tamanho máximo dos cabeçalhos da requisição (bytes)",
  reverse_proxy_log_req_body_max_bytes: "Tamanho máximo do corpo da requisição (bytes)",
  reverse_proxy_log_resp_headers_max_bytes: "Tamanho máximo dos cabeçalhos da resposta (bytes)",
  reverse_proxy_log_resp_body_max_bytes: "Tamanho máximo do corpo da resposta (bytes)",
  max_consecutive_failures: "Máximo de falhas consecutivas",
  max_latency_test_interval: "Intervalo máximo de sondagem de latência das saídas",
  max_authority_latency_test_interval: "Intervalo máximo de teste dos domínios de autoridade",
  max_egress_test_interval: "Intervalo de verificação de atualização do IP de saída",
  latency_test_url: "URL alvo do teste de latência",
  latency_authorities: "Lista de domínios de autoridade do teste de latência",
  p2c_latency_window: "Janela de decaimento de latência do P2C",
  latency_decay_window: "Janela de decaimento da latência histórica",
  cache_flush_interval: "Intervalo de descarga assíncrona do cache",
  cache_flush_dirty_threshold: "Limite de sujeira para descarga do cache",
};

const ALLOCATION_POLICY_LABELS: Record<string, string> = {
  BALANCED: "Equilibrado",
  PREFER_LOW_LATENCY: "Priorizar baixa latência",
  PREFER_IDLE_IP: "Priorizar IP de saída ocioso",
};

const MISS_ACTION_LABELS: Record<string, string> = {
  TREAT_AS_EMPTY: "Tratar como conta vazia",
  REJECT: "Rejeitar requisições de proxy",
};

const EMPTY_ACCOUNT_BEHAVIOR_LABELS: Record<string, string> = {
  RANDOM: "Rotear aleatoriamente",
  FIXED_HEADER: "Extrair cabeçalhos especificados como Conta",
  ACCOUNT_HEADER_RULE: "Extrair Conta pelas regras globais de cabeçalho",
};

function configToForm(config: RuntimeConfig): RuntimeConfigForm {
  return {
    request_log_enabled: config.request_log_enabled,
    reverse_proxy_log_detail_enabled: config.reverse_proxy_log_detail_enabled,
    reverse_proxy_log_req_headers_max_bytes: String(config.reverse_proxy_log_req_headers_max_bytes),
    reverse_proxy_log_req_body_max_bytes: String(config.reverse_proxy_log_req_body_max_bytes),
    reverse_proxy_log_resp_headers_max_bytes: String(config.reverse_proxy_log_resp_headers_max_bytes),
    reverse_proxy_log_resp_body_max_bytes: String(config.reverse_proxy_log_resp_body_max_bytes),
    max_consecutive_failures: String(config.max_consecutive_failures),
    max_latency_test_interval: config.max_latency_test_interval,
    max_authority_latency_test_interval: config.max_authority_latency_test_interval,
    max_egress_test_interval: config.max_egress_test_interval,
    latency_test_url: config.latency_test_url,
    latency_authorities_raw: config.latency_authorities.join("\n"),
    p2c_latency_window: config.p2c_latency_window,
    latency_decay_window: config.latency_decay_window,
    cache_flush_interval: config.cache_flush_interval,
    cache_flush_dirty_threshold: String(config.cache_flush_dirty_threshold),
  };
}

function requiredFieldLabel(field: string): string {
  return translate(field);
}

function parseNonNegativeInt(field: string, raw: string): number {
  const value = raw.trim();
  if (!value) {
    throw new Error(translate("{{field}} não pode estar vazio", { field: requiredFieldLabel(field) }));
  }
  const parsed = Number(value);
  if (!Number.isInteger(parsed) || parsed < 0) {
    throw new Error(translate("{{field}} deve ser um inteiro não negativo", { field: requiredFieldLabel(field) }));
  }
  return parsed;
}

function parseDurationField(field: string, raw: string): string {
  const value = raw.trim();
  if (!value) {
    throw new Error(translate("{{field}} não pode estar vazio", { field: requiredFieldLabel(field) }));
  }
  return value;
}

function parseAuthorities(raw: string): string[] {
  const items = raw
    .split(/[\n,]/)
    .map((item) => item.trim())
    .filter(Boolean);

  return Array.from(new Set(items));
}

function parseForm(form: RuntimeConfigForm): RuntimeConfig {
  const latencyURL = form.latency_test_url.trim();
  if (!latencyURL) {
    throw new Error("A URL alvo do teste de latência não pode estar vazia");
  }
  if (!latencyURL.startsWith("http://") && !latencyURL.startsWith("https://")) {
    throw new Error("A URL alvo do teste de latência deve ser um endereço http/https");
  }

  return {
    request_log_enabled: form.request_log_enabled,
    reverse_proxy_log_detail_enabled: form.reverse_proxy_log_detail_enabled,
    reverse_proxy_log_req_headers_max_bytes: parseNonNegativeInt(
      "Tamanho máximo dos cabeçalhos da requisição (bytes)",
      form.reverse_proxy_log_req_headers_max_bytes,
    ),
    reverse_proxy_log_req_body_max_bytes: parseNonNegativeInt("Tamanho máximo do corpo da requisição (bytes)", form.reverse_proxy_log_req_body_max_bytes),
    reverse_proxy_log_resp_headers_max_bytes: parseNonNegativeInt(
      "Tamanho máximo dos cabeçalhos da resposta (bytes)",
      form.reverse_proxy_log_resp_headers_max_bytes,
    ),
    reverse_proxy_log_resp_body_max_bytes: parseNonNegativeInt(
      "Tamanho máximo do corpo da resposta (bytes)",
      form.reverse_proxy_log_resp_body_max_bytes,
    ),
    max_consecutive_failures: parseNonNegativeInt("Máximo de falhas consecutivas", form.max_consecutive_failures),
    max_latency_test_interval: parseDurationField("Intervalo máximo de sondagem de latência das saídas", form.max_latency_test_interval),
    max_authority_latency_test_interval: parseDurationField(
      "Intervalo máximo de teste dos domínios de autoridade",
      form.max_authority_latency_test_interval,
    ),
    max_egress_test_interval: parseDurationField("Intervalo de verificação de atualização do IP de saída", form.max_egress_test_interval),
    latency_test_url: latencyURL,
    latency_authorities: parseAuthorities(form.latency_authorities_raw),
    p2c_latency_window: parseDurationField("Janela de decaimento de latência do P2C", form.p2c_latency_window),
    latency_decay_window: parseDurationField("Janela de decaimento da latência histórica", form.latency_decay_window),
    cache_flush_interval: parseDurationField("Intervalo de descarga assíncrona do cache", form.cache_flush_interval),
    cache_flush_dirty_threshold: parseNonNegativeInt("Limite de sujeira para descarga do cache", form.cache_flush_dirty_threshold),
  };
}

function displayAllocationPolicy(value: string): string {
  return ALLOCATION_POLICY_LABELS[value] ?? value;
}

function displayMissAction(value: string): string {
  return MISS_ACTION_LABELS[value] ?? value;
}

function displayEmptyAccountBehavior(value: string): string {
  return EMPTY_ACCOUNT_BEHAVIOR_LABELS[value] ?? value;
}

function arrayEquals(a: string[], b: string[]): boolean {
  if (a.length !== b.length) {
    return false;
  }
  for (let i = 0; i < a.length; i += 1) {
    if (a[i] !== b[i]) {
      return false;
    }
  }
  return true;
}

function buildPatch(current: RuntimeConfig, next: RuntimeConfig): RuntimeConfigPatch {
  const patch: RuntimeConfigPatch = {};
  const patchMutable = patch as Record<string, unknown>;

  for (const field of EDITABLE_FIELDS) {
    const currentValue = current[field];
    const nextValue = next[field];

    if (Array.isArray(currentValue) && Array.isArray(nextValue)) {
      if (!arrayEquals(currentValue, nextValue)) {
        patchMutable[field] = nextValue;
      }
      continue;
    }

    if (currentValue !== nextValue) {
      patchMutable[field] = nextValue;
    }
  }

  return patch;
}

export function SystemConfigPage() {
  const { t } = useI18n();
  const [draftForm, setDraftForm] = useState<RuntimeConfigForm | null>(null);
  const [customPatchText, setCustomPatchText] = useState<string | null>(null);
  const { toasts, showToast, dismissToast } = useToast();
  const queryClient = useQueryClient();

  const configQuery = useQuery({
    queryKey: ["system-config"],
    queryFn: getSystemConfig,
    staleTime: 30_000,
  });

  const defaultConfigQuery = useQuery({
    queryKey: ["system-config-default"],
    queryFn: getDefaultSystemConfig,
    staleTime: 30_000,
  });

  const envConfigQuery = useQuery({
    queryKey: ["system-config-env"],
    queryFn: getEnvConfig,
    staleTime: Infinity, // Env config does not change at runtime
  });

  const baseline = configQuery.data ?? null;
  const defaultBaseline = defaultConfigQuery.data ?? null;
  const envBaseline = envConfigQuery.data ?? null;

  const form = useMemo(() => {
    if (!baseline) {
      return null;
    }
    return draftForm ?? configToForm(baseline);
  }, [baseline, draftForm]);

  const parsedResult = useMemo(() => {
    if (!form) {
      return { config: null as RuntimeConfig | null, error: "" };
    }

    try {
      return { config: parseForm(form), error: "" };
    } catch (error) {
      return { config: null, error: formatApiErrorMessage(error, t) };
    }
  }, [form, t]);

  const patchPreview = useMemo<RuntimeConfigPatch>(() => {
    if (!baseline || !parsedResult.config) {
      return {};
    }
    return buildPatch(baseline, parsedResult.config);
  }, [baseline, parsedResult.config]);

  const changedKeys = useMemo(() => Object.keys(patchPreview) as Array<keyof RuntimeConfig>, [patchPreview]);
  const hasUnsavedChanges = changedKeys.length > 0;

  const saveMutation = useMutation({
    mutationFn: async () => {
      if (!baseline || !form) {
        throw new Error("A configuração ainda não foi totalmente carregada");
      }
      let patchToSend: RuntimeConfigPatch;
      if (customPatchText !== null) {
        try {
          patchToSend = JSON.parse(customPatchText);
        } catch {
          throw new Error("O JSON editado manualmente está com formato inválido. Verifique.");
        }
      } else {
        const parsed = parseForm(form);
        patchToSend = buildPatch(baseline, parsed);
      }

      const changedCount = Object.keys(patchToSend).length;
      if (!changedCount) {
        throw new Error("Nenhuma alteração para enviar");
      }
      const updated = await patchSystemConfig(patchToSend);
      return { updated, changedCount };
    },
    onSuccess: ({ updated, changedCount }) => {
      queryClient.setQueryData(["system-config"], updated);
      setDraftForm(null);
      setCustomPatchText(null);
      showToast("success", t("Configuração atualizada ({{count}} alterações)", { count: changedCount }));
    },
    onError: (error) => {
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const setFormField = <K extends keyof RuntimeConfigForm>(key: K, value: RuntimeConfigForm[K]) => {
    setDraftForm((prev) => {
      if (!baseline) {
        return prev;
      }
      const source = prev ?? configToForm(baseline);
      return { ...source, [key]: value };
    });
  };

  const handleRestoreDefault = (key: keyof RuntimeConfigForm) => {
    if (!defaultBaseline || !baseline) {
      showToast("error", "A configuração padrão ainda não foi carregada");
      return;
    }

    const defaultForm = configToForm(defaultBaseline);
    const value = defaultForm[key];

    setDraftForm((prev) => {
      const source = prev ?? configToForm(baseline);
      return { ...source, [key]: value };
    });
  };

  const renderRestoreButton = (fieldKey: keyof RuntimeConfigForm) => {
    const displayVal = defaultBaseline ? (() => {
      const val = configToForm(defaultBaseline)[fieldKey];
      if (typeof val === "boolean") return val ? t("Ligado") : t("Fechar");
      if (val === "") return t("Vazio");
      return String(val);
    })() : "";

    return (
      <button
        type="button"
        title={displayVal ? t("Restaurar padrão: {{value}}", { value: displayVal }) : t("Restaurar padrão")}
        onClick={() => handleRestoreDefault(fieldKey)}
        style={{
          background: "transparent",
          border: "none",
          cursor: "pointer",
          display: "inline-flex",
          alignItems: "center",
          justifyContent: "center",
          color: "var(--text-muted, #888)",
          padding: "4px",
          marginLeft: "4px",
          opacity: 0.6,
          transition: "opacity 0.2s"
        }}
        onMouseEnter={(e) => e.currentTarget.style.opacity = "1"}
        onMouseLeave={(e) => e.currentTarget.style.opacity = "0.6"}
      >
        <RotateCcw size={14} />
      </button>
    );
  };

  const resetDraft = () => {
    setDraftForm(null);
    setCustomPatchText(null);
  };

  const reloadFromServer = async () => {
    if (hasUnsavedChanges) {
      const confirmed = window.confirm(t("Há alterações não salvas. Descartar e recarregar a configuração de runtime?"));
      if (!confirmed) {
        return;
      }
    }

    setDraftForm(null);
    setCustomPatchText(null);
    const result = await configQuery.refetch();
    if (result.data) {
      showToast("success", t("Configuração de runtime mais recente carregada"));
    }
  };

  const handlePatchEdit = (e: React.ChangeEvent<HTMLTextAreaElement>) => {
    setCustomPatchText(e.target.value);
  };

  const defaultPatchText = useMemo(() => {
    return JSON.stringify(patchPreview, null, 2);
  }, [patchPreview]);

  const displayedPatchText = customPatchText ?? defaultPatchText;

  const isSaveDisabled = saveMutation.isPending || (customPatchText === null && (Boolean(parsedResult.error) || !hasUnsavedChanges));

  return (
    <section className="syscfg-page">
      <header className="module-header">
        <div>
          <h2>{t("Configuração do sistema")}</h2>
          <p className="module-description">{t("Ajuste os parâmetros do sistema conforme necessário; as alterações entram em vigor logo após salvar.")}</p>
        </div>
      </header>

      <ToastContainer toasts={toasts} onDismiss={dismissToast} />

      {!form ? (
        <Card className="syscfg-form-card platform-directory-card">
          {(configQuery.isLoading || envConfigQuery.isLoading) ? <p className="muted">{t("Carregando configuração...")}</p> : null}
          {configQuery.isError ? (
            <div className="callout callout-error">
              <AlertTriangle size={14} />
              <span>{formatApiErrorMessage(configQuery.error, t)}</span>
            </div>
          ) : null}
          {envConfigQuery.isError ? (
            <div className="callout callout-error">
              <AlertTriangle size={14} />
              <span>{t("Falha ao carregar a configuração estática")}: {formatApiErrorMessage(envConfigQuery.error, t)}</span>
            </div>
          ) : null}
        </Card>
      ) : (
        <div className="syscfg-layout">
          <div className="syscfg-main" style={{ display: "flex", flexDirection: "column", gap: "24px" }}>
            <Card className="syscfg-form-card platform-directory-card">
              <div className="detail-header">
                <div>
                  <h3>{t("Configuração de runtime")}</h3>
                  <p>{t("Veja e altere as configurações por categoria. Alterações não salvas podem ser revertidas a qualquer momento.")}</p>
                </div>
                <Button variant="secondary" size="sm" onClick={() => void reloadFromServer()} disabled={configQuery.isFetching}>
                  <RefreshCw size={16} className={configQuery.isFetching ? "spin" : undefined} />
                  {t("Atualizar")}
                </Button>
              </div>

              <section className="syscfg-section">
                <h4>{t("Básico e verificações de saúde")}</h4>
                <div className="form-grid">
                  <div className="field-group">
                    <div style={{ display: "flex", alignItems: "center" }}>
                      <label className="field-label" htmlFor="sys-max-fail" style={{ margin: 0 }}>
                        {t("Máximo de falhas consecutivas")}
                      </label>
                      {renderRestoreButton("max_consecutive_failures")}
                    </div>
                    <Input
                      id="sys-max-fail"
                      type="number"
                      min={0}
                      value={form.max_consecutive_failures}
                      onChange={(event) => setFormField("max_consecutive_failures", event.target.value)}
                    />
                  </div>
                </div>
              </section>

              <section className="syscfg-section">
                <h4>{t("Logs de requisição")}</h4>
                <div className="syscfg-checkbox-grid" style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: "16px" }}>
                  <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", background: "var(--surface-sunken, rgba(0,0,0,0.02))", padding: "12px 16px", borderRadius: "8px", border: "1px solid var(--border)" }}>
                    <div style={{ display: "flex", alignItems: "center" }}>
                      <span className="field-label" style={{ margin: 0, fontWeight: 500 }}>{t("Ativar logs de requisição")}</span>
                      {renderRestoreButton("request_log_enabled")}
                    </div>
                    <Switch
                      checked={form.request_log_enabled}
                      onChange={(event) => setFormField("request_log_enabled", event.target.checked)}
                    />
                  </div>
                  <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", background: "var(--surface-sunken, rgba(0,0,0,0.02))", padding: "12px 16px", borderRadius: "8px", border: "1px solid var(--border)" }}>
                    <div style={{ display: "flex", alignItems: "center" }}>
                      <span className="field-label" style={{ margin: 0, fontWeight: 500 }}>{t("Registrar logs detalhados do proxy reverso")}</span>
                      {renderRestoreButton("reverse_proxy_log_detail_enabled")}
                    </div>
                    <Switch
                      checked={form.reverse_proxy_log_detail_enabled}
                      onChange={(event) => setFormField("reverse_proxy_log_detail_enabled", event.target.checked)}
                    />
                  </div>
                </div>

                <div className="form-grid" style={{ marginTop: "16px" }}>
                  <div className="field-group">
                    <div style={{ display: "flex", alignItems: "center" }}>
                      <label className="field-label" htmlFor="sys-req-h-max" style={{ margin: 0 }}>
                        {t("Tamanho máximo dos cabeçalhos da requisição (bytes)")}
                      </label>
                      {renderRestoreButton("reverse_proxy_log_req_headers_max_bytes")}
                    </div>
                    <Input
                      id="sys-req-h-max"
                      type="number"
                      min={0}
                      value={form.reverse_proxy_log_req_headers_max_bytes}
                      onChange={(event) => setFormField("reverse_proxy_log_req_headers_max_bytes", event.target.value)}
                    />
                  </div>

                  <div className="field-group">
                    <div style={{ display: "flex", alignItems: "center" }}>
                      <label className="field-label" htmlFor="sys-req-b-max" style={{ margin: 0 }}>
                        {t("Tamanho máximo do corpo da requisição (bytes)")}
                      </label>
                      {renderRestoreButton("reverse_proxy_log_req_body_max_bytes")}
                    </div>
                    <Input
                      id="sys-req-b-max"
                      type="number"
                      min={0}
                      value={form.reverse_proxy_log_req_body_max_bytes}
                      onChange={(event) => setFormField("reverse_proxy_log_req_body_max_bytes", event.target.value)}
                    />
                  </div>

                  <div className="field-group">
                    <div style={{ display: "flex", alignItems: "center" }}>
                      <label className="field-label" htmlFor="sys-resp-h-max" style={{ margin: 0 }}>
                        {t("Tamanho máximo dos cabeçalhos da resposta (bytes)")}
                      </label>
                      {renderRestoreButton("reverse_proxy_log_resp_headers_max_bytes")}
                    </div>
                    <Input
                      id="sys-resp-h-max"
                      type="number"
                      min={0}
                      value={form.reverse_proxy_log_resp_headers_max_bytes}
                      onChange={(event) => setFormField("reverse_proxy_log_resp_headers_max_bytes", event.target.value)}
                    />
                  </div>

                  <div className="field-group">
                    <div style={{ display: "flex", alignItems: "center" }}>
                      <label className="field-label" htmlFor="sys-resp-b-max" style={{ margin: 0 }}>
                        {t("Tamanho máximo do corpo da resposta (bytes)")}
                      </label>
                      {renderRestoreButton("reverse_proxy_log_resp_body_max_bytes")}
                    </div>
                    <Input
                      id="sys-resp-b-max"
                      type="number"
                      min={0}
                      value={form.reverse_proxy_log_resp_body_max_bytes}
                      onChange={(event) => setFormField("reverse_proxy_log_resp_body_max_bytes", event.target.value)}
                    />
                  </div>
                </div>
              </section>

              <section className="syscfg-section">
                <h4>{t("Sondagem e roteamento")}</h4>
                <div className="form-grid">
                  <div className="field-group field-span-2">
                    <div style={{ display: "flex", alignItems: "center" }}>
                      <label className="field-label" htmlFor="sys-latency-url" style={{ margin: 0 }}>
                        {t("URL alvo do teste de latência")}
                      </label>
                      {renderRestoreButton("latency_test_url")}
                    </div>
                    <Input
                      id="sys-latency-url"
                      value={form.latency_test_url}
                      onChange={(event) => setFormField("latency_test_url", event.target.value)}
                    />
                  </div>

                  <div className="field-group">
                    <div style={{ display: "flex", alignItems: "center" }}>
                      <label className="field-label" htmlFor="sys-max-latency-int" style={{ margin: 0 }}>
                        {t("Intervalo máximo de sondagem de latência das saídas")}
                      </label>
                      {renderRestoreButton("max_latency_test_interval")}
                    </div>
                    <Input
                      id="sys-max-latency-int"
                      value={form.max_latency_test_interval}
                      onChange={(event) => setFormField("max_latency_test_interval", event.target.value)}
                    />
                  </div>

                  <div className="field-group">
                    <div style={{ display: "flex", alignItems: "center" }}>
                      <label className="field-label" htmlFor="sys-max-auth-latency-int" style={{ margin: 0 }}>
                        {t("Intervalo máximo de teste dos domínios de autoridade")}
                      </label>
                      {renderRestoreButton("max_authority_latency_test_interval")}
                    </div>
                    <Input
                      id="sys-max-auth-latency-int"
                      value={form.max_authority_latency_test_interval}
                      onChange={(event) => setFormField("max_authority_latency_test_interval", event.target.value)}
                    />
                  </div>

                  <div className="field-group">
                    <div style={{ display: "flex", alignItems: "center" }}>
                      <label className="field-label" htmlFor="sys-max-egress-int" style={{ margin: 0 }}>
                        {t("Intervalo de verificação de atualização do IP de saída")}
                      </label>
                      {renderRestoreButton("max_egress_test_interval")}
                    </div>
                    <Input
                      id="sys-max-egress-int"
                      value={form.max_egress_test_interval}
                      onChange={(event) => setFormField("max_egress_test_interval", event.target.value)}
                    />
                  </div>

                  <div className="field-group">
                    <div style={{ display: "flex", alignItems: "center" }}>
                      <label className="field-label" htmlFor="sys-p2c-window" style={{ margin: 0 }}>
                        {t("Janela de decaimento de latência do P2C")}
                      </label>
                      {renderRestoreButton("p2c_latency_window")}
                    </div>
                    <Input
                      id="sys-p2c-window"
                      value={form.p2c_latency_window}
                      onChange={(event) => setFormField("p2c_latency_window", event.target.value)}
                    />
                  </div>

                  <div className="field-group">
                    <div style={{ display: "flex", alignItems: "center" }}>
                      <label className="field-label" htmlFor="sys-decay-window" style={{ margin: 0 }}>
                        {t("Janela de decaimento da latência histórica")}
                      </label>
                      {renderRestoreButton("latency_decay_window")}
                    </div>
                    <Input
                      id="sys-decay-window"
                      value={form.latency_decay_window}
                      onChange={(event) => setFormField("latency_decay_window", event.target.value)}
                    />
                  </div>

                  <div className="field-group field-span-2">
                    <div style={{ display: "flex", alignItems: "center" }}>
                      <label className="field-label" htmlFor="sys-latency-authorities" style={{ margin: 0 }}>
                        {t("Lista de domínios de autoridade do teste de latência")}
                      </label>
                      {renderRestoreButton("latency_authorities_raw")}
                    </div>
                    <Textarea
                      id="sys-latency-authorities"
                      rows={4}
                      placeholder={"gstatic.com\ngoogle.com\ncloudflare.com"}
                      value={form.latency_authorities_raw}
                      onChange={(event) => setFormField("latency_authorities_raw", event.target.value)}
                    />
                  </div>
                </div>
              </section>

              <section className="syscfg-section">
                <h4>{t("Política de persistência")}</h4>
                <div className="form-grid">
                  <div className="field-group">
                    <div style={{ display: "flex", alignItems: "center" }}>
                      <label className="field-label" htmlFor="sys-cache-flush-int" style={{ margin: 0 }}>
                        {t("Intervalo de descarga assíncrona do cache")}
                      </label>
                      {renderRestoreButton("cache_flush_interval")}
                    </div>
                    <Input
                      id="sys-cache-flush-int"
                      value={form.cache_flush_interval}
                      onChange={(event) => setFormField("cache_flush_interval", event.target.value)}
                    />
                  </div>

                  <div className="field-group">
                    <div style={{ display: "flex", alignItems: "center" }}>
                      <label className="field-label" htmlFor="sys-cache-threshold" style={{ margin: 0 }}>
                        {t("Limite de sujeira para descarga do cache")}
                      </label>
                      {renderRestoreButton("cache_flush_dirty_threshold")}
                    </div>
                    <Input
                      id="sys-cache-threshold"
                      type="number"
                      min={0}
                      value={form.cache_flush_dirty_threshold}
                      onChange={(event) => setFormField("cache_flush_dirty_threshold", event.target.value)}
                    />
                  </div>

                </div>
              </section>
            </Card>

            {envBaseline && (
              <Card className="syscfg-form-card platform-directory-card syscfg-static-card">
                <div className="detail-header">
                  <div>
                    <h3>{t("Configuração estática")}</h3>
                    <p>{t("Configuração somente leitura vinda de variáveis de ambiente e parâmetros de inicialização.")}</p>
                  </div>
                  <Button
                    variant="secondary"
                    size="sm"
                    onClick={async () => {
                      const result = await envConfigQuery.refetch();
                      if (result.data) showToast("success", t("Configuração estática mais recente carregada"));
                    }}
                    disabled={envConfigQuery.isFetching}
                  >
                    <RefreshCw size={16} className={envConfigQuery.isFetching ? "spin" : undefined} />
                    {t("Atualizar")}
                  </Button>
                </div>

                <section className="syscfg-section">
                  <h4>{t("Diretórios e portas")}</h4>
                  <div className="form-grid">
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Diretório de cache de dados")}</label>
                      <Input readOnly disabled value={envBaseline.cache_dir} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Diretório de armazenamento de estado")}</label>
                      <Input readOnly disabled value={envBaseline.state_dir} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Diretório de retenção de logs")}</label>
                      <Input readOnly disabled value={envBaseline.log_dir} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Endereço de escuta unificado")}</label>
                      <Input readOnly disabled value={envBaseline.listen_address} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Porta de serviço unificada")}</label>
                      <Input readOnly disabled value={String(envBaseline.resin_port)} />
                    </div>
                  </div>
                </section>

                <section className="syscfg-section">
                  <h4>{t("Limites globais e ajuste de desempenho")}</h4>
                  <div className="form-grid">
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Tamanho máximo do corpo do plano de controle")}</label>
                      <Input readOnly disabled value={String(envBaseline.api_max_body_bytes)} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Máximo de entradas na tabela de latência")}</label>
                      <Input readOnly disabled value={String(envBaseline.max_latency_table_entries)} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Concorrência de sondagem das saídas")}</label>
                      <Input readOnly disabled value={String(envBaseline.probe_concurrency)} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Tempo limite de sondagem")}</label>
                      <Input readOnly disabled value={envBaseline.probe_timeout} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Tempo limite para buscar recursos")}</label>
                      <Input readOnly disabled value={envBaseline.resource_fetch_timeout} />
                    </div>
                    <div className="field-group field-span-2">
                      <label className="field-label" style={{ margin: 0 }}>{t("Upstreams DNS das saídas")}</label>
                      <Textarea
                        readOnly
                        disabled
                        rows={3}
                        value={envBaseline.node_dns_upstreams?.join("\n") || t("Nenhum")}
                      />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Agendamento de atualização do GeoIP")}</label>
                      <Input readOnly disabled value={envBaseline.geoip_update_schedule} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Máximo de conexões ociosas do transporte do proxy")}</label>
                      <Input readOnly disabled value={String(envBaseline.proxy_transport_max_idle_conns)} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Máximo de conexões ociosas por host")}</label>
                      <Input readOnly disabled value={String(envBaseline.proxy_transport_max_idle_conns_per_host)} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Tempo limite de conexão ociosa")}</label>
                      <Input readOnly disabled value={envBaseline.proxy_transport_idle_conn_timeout} />
                    </div>
                    <div className="field-group field-span-2">
                      <label className="field-label" style={{ margin: 0 }}>{t("Destinos diretos do proxy")}</label>
                      <Textarea
                        readOnly
                        disabled
                        rows={3}
                        value={envBaseline.proxy_bypass_rules?.join("\n") || t("Nenhum")}
                      />
                    </div>
                  </div>
                </section>

                <section className="syscfg-section">
                  <h4>{t("Regra padrão de fallback da plataforma")}</h4>
                  <div className="form-grid">
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("TTL padrão da sessão fixa")}</label>
                      <Input readOnly disabled value={envBaseline.default_platform_sticky_ttl} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Política padrão de alocação de saídas")}</label>
                      <Input readOnly disabled value={t(displayAllocationPolicy(envBaseline.default_platform_allocation_policy))} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Comportamento padrão de não correspondência do proxy reverso")}</label>
                      <Input readOnly disabled value={t(displayMissAction(envBaseline.default_platform_reverse_proxy_miss_action))} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Comportamento padrão de conta vazia do proxy reverso")}</label>
                      <Input
                        readOnly
                        disabled
                        value={t(displayEmptyAccountBehavior(envBaseline.default_platform_reverse_proxy_empty_account_behavior))}
                      />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Lista padrão de cabeçalhos de conta fixa do proxy reverso")}</label>
                      <Textarea
                        readOnly
                        disabled
                        rows={3}
                        value={envBaseline.default_platform_reverse_proxy_fixed_account_header || t("Nenhum")}
                      />
                    </div>
                    <div className="field-group field-span-2">
                      <label className="field-label" style={{ margin: 0 }}>{t("Lista negra regex padrão")}</label>
                      <Textarea readOnly disabled rows={3} value={envBaseline.default_platform_regex_filters?.join("\n") || t("Nenhum")} />
                    </div>
                    <div className="field-group field-span-2">
                      <label className="field-label" style={{ margin: 0 }}>{t("Lista negra de regiões padrão")}</label>
                      <Textarea readOnly disabled rows={2} value={envBaseline.default_platform_region_filters?.join(",") || t("Nenhum")} />
                    </div>
                  </div>
                </section>

                <section className="syscfg-section">
                  <h4>{t("Logs de requisição persistidos")}</h4>
                  <div className="form-grid">
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Tamanho da fila")}</label>
                      <Input readOnly disabled value={String(envBaseline.request_log_queue_size)} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Tamanho do lote de gravação")}</label>
                      <Input readOnly disabled value={String(envBaseline.request_log_queue_flush_batch_size)} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Intervalo de gravação em disco")}</label>
                      <Input readOnly disabled value={envBaseline.request_log_queue_flush_interval} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Limite de retenção do banco de dados")}</label>
                      <Input readOnly disabled value={envBaseline.request_log_db_max_mb + " MB"} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Número de shards antigos do banco mantidos")}</label>
                      <Input readOnly disabled value={String(envBaseline.request_log_db_retain_count)} />
                    </div>
                  </div>
                </section>

                <section className="syscfg-section">
                  <h4>{t("Métricas de observabilidade")}</h4>
                  <div className="form-grid">
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Intervalo de amostragem da vazão")}</label>
                      <Input readOnly disabled value={envBaseline.metric_throughput_interval_seconds + "s"} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Tempo de retenção da vazão")}</label>
                      <Input readOnly disabled value={envBaseline.metric_throughput_retention_seconds + "s"} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Intervalo de amostragem das conexões")}</label>
                      <Input readOnly disabled value={envBaseline.metric_connections_interval_seconds + "s"} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Tempo de retenção das conexões")}</label>
                      <Input readOnly disabled value={envBaseline.metric_connections_retention_seconds + "s"} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Número de buckets das métricas de concessões e conexões")}</label>
                      <Input readOnly disabled value={envBaseline.metric_bucket_seconds + "s"} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Intervalo de amostragem das concessões")}</label>
                      <Input readOnly disabled value={envBaseline.metric_leases_interval_seconds + "s"} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Tempo de retenção das concessões")}</label>
                      <Input readOnly disabled value={envBaseline.metric_leases_retention_seconds + "s"} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Largura do bucket do histograma de latência")}</label>
                      <Input readOnly disabled value={envBaseline.metric_latency_bin_width_ms + "ms"} />
                    </div>
                    <div className="field-group">
                      <label className="field-label" style={{ margin: 0 }}>{t("Valor de corte do histograma de latência")}</label>
                      <Input readOnly disabled value={envBaseline.metric_latency_bin_overflow_ms + "ms"} />
                    </div>
                  </div>
                </section>

                <section className="syscfg-section">
                  <h4>{t("Status da autenticação do serviço")}</h4>
                  <div className="syscfg-checkbox-grid" style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: "16px" }}>
                    <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", background: "var(--surface-sunken, rgba(0,0,0,0.02))", padding: "12px 16px", borderRadius: "8px", border: "1px solid var(--border)", opacity: 0.7 }}>
                      <span className="field-label" style={{ margin: 0, fontWeight: 500 }}>{t("Token de administrador configurado")}</span>
                      <Switch checked={envBaseline.admin_token_set} disabled />
                    </div>
                    <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", background: "var(--surface-sunken, rgba(0,0,0,0.02))", padding: "12px 16px", borderRadius: "8px", border: "1px solid var(--border)", opacity: 0.7 }}>
                      <span className="field-label" style={{ margin: 0, fontWeight: 500 }}>{t("Token de proxy configurado")}</span>
                      <Switch checked={envBaseline.proxy_token_set} disabled />
                    </div>
                  </div>
                </section>
              </Card>
            )}
          </div>

          <div className="syscfg-side">
            <Card className="syscfg-summary-card platform-directory-card">
              <div className="detail-header">
                <div>
                  <h3>{t("Resumo das alterações")}</h3>
                  <p>{hasUnsavedChanges ? t("{{count}} alterações pendentes", { count: changedKeys.length }) : t("Nenhuma alteração não salva")}</p>
                </div>
              </div>

              {parsedResult.error && customPatchText === null ? (
                <div className="callout callout-error">
                  <AlertTriangle size={14} />
                  <span>{parsedResult.error}</span>
                </div>
              ) : null}

              {changedKeys.length ? (
                <div className="syscfg-change-list">
                  {changedKeys.map((field) => (
                    <Badge key={field} variant="neutral">
                      {t(FIELD_LABELS[field])}
                    </Badge>
                  ))}
                </div>
              ) : (
                <div className="empty-box">
                  <Sparkles size={16} />
                  <p>{t("As alterações aparecerão aqui")}</p>
                </div>
              )}

              <div style={{ marginTop: "16px" }}>
                <p style={{ fontSize: "12px", color: "var(--text-muted)", marginBottom: "8px" }}>
                  {t("Pré-visualização do conteúdo a salvar")} {customPatchText !== null && <span style={{ color: "var(--primary)" }}>{t("(editado manualmente)")}</span>}
                </p>
                <Textarea
                  value={displayedPatchText}
                  onChange={handlePatchEdit}
                  rows={10}
                  style={{ fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", "Courier New", monospace', fontSize: "12px", width: "100%", resize: "vertical", backgroundColor: "var(--surface-sunken)", border: "1px solid var(--border)", borderRadius: "var(--radius)" }}
                  spellCheck={false}
                />
              </div>

              <div className="detail-actions" style={{ justifyContent: "flex-end", marginTop: "16px" }}>
                <Button
                  onClick={() => void saveMutation.mutateAsync()}
                  disabled={isSaveDisabled}
                >
                  <Save size={14} />
                  {saveMutation.isPending ? t("Salvando...") : t("Salvar configuração")}
                </Button>
                <Button variant="ghost" onClick={resetDraft} disabled={(customPatchText === null && !hasUnsavedChanges) || saveMutation.isPending}>
                  <RotateCcw size={14} />
                  {t("Redefinir rascunho")}
                </Button>
              </div>
            </Card>
          </div>
        </div>
      )}
    </section>
  );
}
