import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertTriangle,
  Info,
  LockKeyhole,
  Pencil,
  Plus,
  RefreshCw,
  Sparkles,
  Trash2,
  X,
} from "lucide-react";
import { type FormEvent, useEffect, useState } from "react";
import { Badge } from "../../components/ui/Badge";
import { Button } from "../../components/ui/Button";
import { Card } from "../../components/ui/Card";
import { Input } from "../../components/ui/Input";
import { OffsetPagination } from "../../components/ui/OffsetPagination";
import { Switch } from "../../components/ui/Switch";
import { Textarea } from "../../components/ui/Textarea";
import { ToastContainer } from "../../components/ui/Toast";
import { useToast } from "../../hooks/useToast";
import { useI18n } from "../../i18n";
import { formatApiErrorMessage } from "../../lib/error-message";
import { readPageSize, savePageSize } from "../../lib/page-size";
import { createEndpoint, deleteEndpoint, listEndpoints, updateEndpoint } from "./api";
import type { Endpoint, EndpointInput } from "./types";

type EndpointFormState = {
  port: string;
  enabled: boolean;
  allow_management: boolean;
  require_proxy_auth_info: boolean;
  allow_http_forward: boolean;
  allow_http_reverse: boolean;
  allow_socks5: boolean;
  allowed_cidrs: string;
};

type TranslateFn = (text: string, options?: Record<string, unknown>) => string;

const EMPTY_ENDPOINTS: Endpoint[] = [];
const PAGE_SIZE_OPTIONS = [10, 20, 50, 100] as const;
const REQUIRE_PROXY_AUTH_LABEL = "Exigir autenticação do cliente";
const REQUIRE_PROXY_AUTH_HINT = `Alguns aplicativos, como navegadores, só enviam informações de autenticação quando o servidor proxy exige autenticação explicitamente.
Por isso, quando o Resin não tem token de proxy configurado, esses aplicativos não enviam campos de autenticação ao Resin, o que resulta em informações de plataforma e conta ausentes.
Se a sua implantação do Resin não tem token de proxy configurado e precisa dar suporte a esses aplicativos, ative esta opção.
Observação: depois de ativada, requisições sem informações de autenticação são rejeitadas em vez de tratadas como plataforma Default.`;

const DEFAULT_FORM: EndpointFormState = {
  port: "",
  enabled: true,
  allow_management: false,
  require_proxy_auth_info: false,
  allow_http_forward: true,
  allow_http_reverse: true,
  allow_socks5: true,
  allowed_cidrs: "",
};

function endpointToForm(endpoint: Endpoint | null): EndpointFormState {
  if (!endpoint) {
    return DEFAULT_FORM;
  }

  return {
    port: String(endpoint.port),
    enabled: endpoint.enabled,
    allow_management: endpoint.allow_management,
    require_proxy_auth_info:
      endpoint.require_proxy_auth_info && (endpoint.allow_http_forward || endpoint.allow_socks5),
    allow_http_forward: endpoint.allow_http_forward,
    allow_http_reverse: endpoint.allow_http_reverse,
    allow_socks5: endpoint.allow_socks5,
    allowed_cidrs: endpoint.allowed_cidrs.join("\n"),
  };
}

function parseEndpointForm(
  form: EndpointFormState,
  endpoints: Endpoint[],
  editingID: string | null,
  t: TranslateFn,
): EndpointInput {
  const port = Number(form.port.trim());
  if (!Number.isInteger(port) || port < 1 || port > 65535) {
    throw new Error(t("A porta deve ser um inteiro entre 1 e 65535"));
  }
  if (endpoints.some((endpoint) => endpoint.id !== editingID && endpoint.port === port)) {
    throw new Error(t("A porta {{port}} já está em uso por outro ponto de acesso", { port }));
  }

  const allowProxy = form.allow_http_forward || form.allow_http_reverse || form.allow_socks5;
  if (!form.allow_management && !allowProxy) {
    throw new Error(t("Ative o painel de administração ou pelo menos um recurso de proxy"));
  }
  if (form.require_proxy_auth_info && !form.allow_http_forward && !form.allow_socks5) {
    throw new Error(t("Exigir informações de autenticação do cliente requer proxy HTTP direto ou proxy SOCKS5"));
  }

  return {
    port,
    enabled: form.enabled,
    allow_management: form.allow_management,
    allow_proxy: allowProxy,
    require_proxy_auth_info: form.require_proxy_auth_info,
    allow_http_forward: form.allow_http_forward,
    allow_http_reverse: form.allow_http_reverse,
    allow_socks5: form.allow_socks5,
    allowed_cidrs: form.allowed_cidrs
      .split(/[\s,;]+/)
      .map((item) => item.trim())
      .filter(Boolean),
  };
}

function statusPresentation(status: string, t: TranslateFn) {
  switch (status) {
    case "active":
      return { label: t("Em execução"), variant: "success" as const };
    case "starting":
      return { label: t("Iniciando"), variant: "warning" as const };
    case "error":
      return { label: t("Erro"), variant: "danger" as const };
    default:
      return { label: t("Inativo"), variant: "neutral" as const };
  }
}

type EndpointFormProps = {
  endpoint: Endpoint | null;
  endpoints: Endpoint[];
  pending: boolean;
  onClose: () => void;
  onSubmit: (input: EndpointInput) => Promise<void>;
};

function EndpointForm({ endpoint, endpoints, pending, onClose, onSubmit }: EndpointFormProps) {
  const { t } = useI18n();
  const [form, setForm] = useState<EndpointFormState>(() => endpointToForm(endpoint));
  const [formError, setFormError] = useState("");
  const isEditing = Boolean(endpoint);
  const readOnly = endpoint?.read_only ?? false;
  const authPolicyAvailable = form.allow_http_forward || form.allow_socks5;

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape" && !pending) {
        onClose();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [onClose, pending]);

  const setProtocol = (
    field: "allow_http_forward" | "allow_http_reverse" | "allow_socks5",
    enabled: boolean,
  ) => {
    setForm((current) => {
      const next = { ...current, [field]: enabled };
      if (!next.allow_http_forward && !next.allow_socks5) {
        next.require_proxy_auth_info = false;
      }
      return next;
    });
    setFormError("");
  };

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (readOnly) {
      return;
    }
    let input: EndpointInput;
    try {
      input = parseEndpointForm(form, endpoints, endpoint?.id ?? null, t);
    } catch (error) {
      setFormError(error instanceof Error ? error.message : t("Erro desconhecido"));
      return;
    }
    setFormError("");
    void onSubmit(input).catch(() => undefined);
  };

  return (
    <form className="form-grid" onSubmit={handleSubmit}>
      <div className="subscription-switch-item field-span-2">
        <label className="subscription-switch-label" htmlFor="endpoint-enabled">
          {t("Ativado")}
        </label>
        <Switch
          id="endpoint-enabled"
          checked={form.enabled}
          disabled={readOnly}
          onChange={(event) => {
            setForm((current) => ({ ...current, enabled: event.target.checked }));
            setFormError("");
          }}
        />
      </div>

      <div className="field-group field-span-2">
        <label className="field-label" htmlFor="endpoint-port">
          {t("Porta de escuta")}
        </label>
        <Input
          id="endpoint-port"
          type="number"
          min={1}
          max={65535}
          step={1}
          inputMode="numeric"
          autoFocus={!readOnly}
          disabled={readOnly}
          value={form.port}
          onChange={(event) => {
            setForm((current) => ({ ...current, port: event.target.value }));
            setFormError("");
          }}
        />
      </div>

      <div className="field-group field-span-2">
        <label className="field-label" htmlFor="endpoint-allowed-cidrs">
          {t("IPs permitidos (CIDR)")}
        </label>
        <Textarea
          id="endpoint-allowed-cidrs"
          rows={3}
          placeholder="10.0.0.0/8&#10;192.168.1.0/24&#10;2001:db8::/32"
          disabled={readOnly}
          value={form.allowed_cidrs}
          onChange={(event) => {
            setForm((current) => ({ ...current, allowed_cidrs: event.target.value }));
            setFormError("");
          }}
        />
        <p className="muted">{t("Vazio aceita todas as origens; conexões fora da lista são fechadas imediatamente")}</p>
      </div>

      <div className="field-group field-span-2">
        <label className="field-label">{t("Recursos de acesso")}</label>
        <div className="subscription-switch-group">
          <div className="subscription-switch-item">
            <label className="subscription-switch-label" htmlFor="endpoint-management">
              {t("Login no painel de administração")}
            </label>
            <Switch
              id="endpoint-management"
              checked={form.allow_management}
              disabled={readOnly}
              onChange={(event) => {
                setForm((current) => ({ ...current, allow_management: event.target.checked }));
                setFormError("");
              }}
            />
          </div>

          <div className="subscription-switch-item">
            <label className="subscription-switch-label" htmlFor="endpoint-http-forward">
              {t("Proxy HTTP direto")}
            </label>
            <Switch
              id="endpoint-http-forward"
              checked={form.allow_http_forward}
              disabled={readOnly}
              onChange={(event) => setProtocol("allow_http_forward", event.target.checked)}
            />
          </div>

          <div className="subscription-switch-item">
            <label className="subscription-switch-label" htmlFor="endpoint-http-reverse">
              {t("Proxy HTTP reverso")}
            </label>
            <Switch
              id="endpoint-http-reverse"
              checked={form.allow_http_reverse}
              disabled={readOnly}
              onChange={(event) => setProtocol("allow_http_reverse", event.target.checked)}
            />
          </div>

          <div className="subscription-switch-item">
            <label className="subscription-switch-label" htmlFor="endpoint-socks5">
              {t("Proxy SOCKS5")}
            </label>
            <Switch
              id="endpoint-socks5"
              checked={form.allow_socks5}
              disabled={readOnly}
              onChange={(event) => setProtocol("allow_socks5", event.target.checked)}
            />
          </div>
        </div>
      </div>

      <div className="field-group field-span-2">
        <label className="field-label">{t("Política de autenticação")}</label>
        <div className="subscription-switch-item">
          <label className="subscription-switch-label" htmlFor="endpoint-require-auth-info">
            <span>{t(REQUIRE_PROXY_AUTH_LABEL)}</span>
            <span
              className="subscription-info-icon"
              title={t(REQUIRE_PROXY_AUTH_HINT)}
              aria-label={t(REQUIRE_PROXY_AUTH_HINT)}
              tabIndex={0}
            >
              <Info size={13} />
            </span>
          </label>
          <Switch
            id="endpoint-require-auth-info"
            checked={form.require_proxy_auth_info}
            disabled={readOnly || !authPolicyAvailable}
            onChange={(event) =>
              setForm((current) => ({ ...current, require_proxy_auth_info: event.target.checked }))
            }
          />
        </div>
      </div>

      {formError ? (
        <div className="callout callout-error field-span-2" role="alert">
          <AlertTriangle size={14} />
          <span>{formError}</span>
        </div>
      ) : null}

      {isEditing && !readOnly ? (
        <div className="platform-config-actions">
          <Button type="submit" disabled={pending}>
            {pending ? t("Salvando...") : t("Salvar configuração")}
          </Button>
        </div>
      ) : !isEditing ? (
        <div className="detail-actions" style={{ justifyContent: "flex-end" }}>
          <Button variant="secondary" onClick={onClose} disabled={pending}>
            {t("Cancelar")}
          </Button>
          <Button type="submit" disabled={pending}>
            {pending ? t("Criando...") : t("Criar")}
          </Button>
        </div>
      ) : null}
    </form>
  );
}

export function EndpointsPage() {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const { toasts, showToast, dismissToast } = useToast();
  const [page, setPage] = useState(0);
  const [pageSize, setPageSize] = useState<number>(() => readPageSize("endpoints", PAGE_SIZE_OPTIONS, 20));
  const [createModalOpen, setCreateModalOpen] = useState(false);
  const [editingEndpoint, setEditingEndpoint] = useState<Endpoint | null>(null);
  const [pendingEnabledStates, setPendingEnabledStates] = useState<Map<string, boolean>>(
    () => new Map(),
  );

  const endpointsQuery = useQuery({
    queryKey: ["endpoints", "page", page, pageSize],
    queryFn: () => listEndpoints({ limit: pageSize, offset: page * pageSize }),
    placeholderData: (previousData) => previousData,
    refetchInterval: 15_000,
  });
  const endpoints = endpointsQuery.data?.items ?? EMPTY_ENDPOINTS;
  const totalEndpoints = endpointsQuery.data?.total ?? 0;
  const totalPages = Math.max(1, Math.ceil(totalEndpoints / pageSize));
  const currentPage = Math.min(page, totalPages - 1);

  const invalidateEndpoints = async () => {
    await queryClient.invalidateQueries({ queryKey: ["endpoints"] });
  };

  const createMutation = useMutation({
    mutationFn: createEndpoint,
    onSuccess: async (endpoint) => {
      await invalidateEndpoints();
      setCreateModalOpen(false);
      showToast("success", t("Ponto de acesso :{{port}} criado", { port: endpoint.port }));
    },
    onError: (error) => {
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const updateMutation = useMutation({
    mutationFn: ({ id, input }: { id: string; input: EndpointInput }) => updateEndpoint(id, input),
    onSuccess: async (endpoint) => {
      await invalidateEndpoints();
      setEditingEndpoint(null);
      showToast("success", t("Ponto de acesso :{{port}} atualizado", { port: endpoint.port }));
    },
    onError: (error) => {
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const toggleEnabledMutation = useMutation({
    mutationFn: ({ endpoint, enabled }: { endpoint: Endpoint; enabled: boolean }) =>
      updateEndpoint(endpoint.id, { enabled }),
    onSuccess: async (endpoint, { enabled }) => {
      await invalidateEndpoints();
      showToast(
        "success",
        enabled
          ? t("Ponto de acesso :{{port}} ativado", { port: endpoint.port })
          : t("Ponto de acesso :{{port}} desativado", { port: endpoint.port }),
      );
    },
    onError: (error) => {
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const deleteMutation = useMutation({
    mutationFn: async (endpoint: Endpoint) => {
      await deleteEndpoint(endpoint.id);
      return endpoint;
    },
    onSuccess: async (endpoint) => {
      if (endpoints.length === 1 && page > 0) {
        setPage(page - 1);
      }
      if (editingEndpoint?.id === endpoint.id) {
        setEditingEndpoint(null);
      }
      await invalidateEndpoints();
      showToast("success", t("Ponto de acesso :{{port}} excluído", { port: endpoint.port }));
    },
    onError: (error) => {
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const openCreateModal = () => {
    setEditingEndpoint(null);
    setCreateModalOpen(true);
  };

  const openEditDrawer = (endpoint: Endpoint) => {
    setCreateModalOpen(false);
    setEditingEndpoint(endpoint);
  };

  const closeCreateModal = () => {
    setCreateModalOpen(false);
  };

  const closeEditDrawer = () => {
    setEditingEndpoint(null);
  };

  const changePageSize = (nextPageSize: number) => {
    savePageSize("endpoints", nextPageSize);
    setPageSize(nextPageSize);
    setPage(0);
  };

  const submitCreateEndpoint = async (input: EndpointInput) => {
    await createMutation.mutateAsync(input);
  };

  const submitUpdateEndpoint = async (input: EndpointInput) => {
    if (!editingEndpoint || editingEndpoint.read_only) {
      return;
    }
    await updateMutation.mutateAsync({ id: editingEndpoint.id, input });
  };

  const handleDelete = async (endpoint: Endpoint) => {
    if (endpoint.read_only) {
      return;
    }
    const confirmed = window.confirm(t("Excluir o ponto de acesso :{{port}}? Esta porta deixará de escutar imediatamente.", { port: endpoint.port }));
    if (!confirmed) {
      return;
    }
    await deleteMutation.mutateAsync(endpoint).catch(() => undefined);
  };

  const handleEnabledChange = async (endpoint: Endpoint, enabled: boolean) => {
    if (endpoint.read_only || pendingEnabledStates.has(endpoint.id)) {
      return;
    }
    setPendingEnabledStates((current) => new Map(current).set(endpoint.id, enabled));
    try {
      await toggleEnabledMutation.mutateAsync({ endpoint, enabled });
    } catch {
      // The mutation callback surfaces the API error.
    } finally {
      setPendingEnabledStates((current) => {
        const next = new Map(current);
        next.delete(endpoint.id);
        return next;
      });
    }
  };

  return (
    <section className="platform-page">
      <header className="module-header">
        <div>
          <h2>{t("Pontos de acesso")}</h2>
          <p className="module-description">{t("Gerencie as portas de escuta e os recursos de acesso disponíveis em cada uma.")}</p>
        </div>
      </header>

      <ToastContainer toasts={toasts} onDismiss={dismissToast} />

      <Card className="platform-list-card platform-directory-card endpoint-toolbar-card">
        <div className="list-card-header">
          <div>
            <h3>{t("Lista de pontos de acesso")}</h3>
            <p>{t("{{count}} pontos de acesso", { count: totalEndpoints })}</p>
          </div>
          <div className="endpoint-toolbar-actions">
            <Button variant="secondary" size="sm" onClick={openCreateModal}>
              <Plus size={16} />
              {t("Criar")}
            </Button>
            <Button
              variant="secondary"
              size="sm"
              onClick={() => void endpointsQuery.refetch()}
              disabled={endpointsQuery.isFetching}
            >
              <RefreshCw size={16} className={endpointsQuery.isFetching ? "spin" : undefined} />
              {t("Atualizar")}
            </Button>
          </div>
        </div>
      </Card>

      <Card className="platform-cards-container">
        {endpointsQuery.isLoading ? <p className="muted">{t("Carregando pontos de acesso...")}</p> : null}

        {endpointsQuery.isError ? (
          <div className="callout callout-error">
            <AlertTriangle size={14} />
            <span>{formatApiErrorMessage(endpointsQuery.error, t)}</span>
          </div>
        ) : null}

        {!endpointsQuery.isLoading && !endpointsQuery.isError && endpoints.length === 0 ? (
          <div className="empty-box">
            <Sparkles size={16} />
            <p>{t("Nenhum ponto de acesso")}</p>
          </div>
        ) : null}

        <div className="endpoint-list">
          {endpoints.map((endpoint) => {
            const status = statusPresentation(endpoint.status, t);
            const displayedEnabled = pendingEnabledStates.get(endpoint.id) ?? endpoint.enabled;
            const enabledToggleLabel = endpoint.read_only
              ? t("O ponto de acesso padrão é definido pela porta do ambiente e não pode ser alterado nem excluído")
              : displayedEnabled
                ? t("Desativar ponto de acesso :{{port}}", { port: endpoint.port })
                : t("Ativar ponto de acesso :{{port}}", { port: endpoint.port });
            const capabilities = [
              { label: t("Login no painel de administração"), enabled: endpoint.allow_management },
              { label: t("Proxy HTTP direto"), enabled: endpoint.allow_http_forward },
              { label: t("Proxy HTTP reverso"), enabled: endpoint.allow_http_reverse },
              { label: t("Proxy SOCKS5"), enabled: endpoint.allow_socks5 },
              {
                label: t("Exigir autenticação do cliente"),
                enabled: endpoint.require_proxy_auth_info,
              },
            ];

            return (
              <article
                className={`platform-tile endpoint-tile${endpoint.read_only ? " is-read-only" : ""}`}
                key={endpoint.id}
                onClick={endpoint.read_only ? undefined : () => openEditDrawer(endpoint)}
              >
                <div className="platform-tile-head">
                  <div className="endpoint-tile-heading">
                    <span
                      className={`endpoint-status-dot is-${status.variant}`}
                      title={status.label}
                      role="img"
                      aria-label={status.label}
                    />
                    <p>{endpoint.port}</p>
                    {endpoint.read_only ? (
                      <div className="endpoint-tile-badges">
                        <Badge
                          variant="info"
                          title={t("O ponto de acesso padrão é definido pela porta do ambiente e não pode ser alterado nem excluído")}
                        >
                          <LockKeyhole size={10} />
                          {t("Padrão · somente leitura")}
                        </Badge>
                      </div>
                    ) : null}
                  </div>

                  <span
                    className="endpoint-enabled-toggle"
                    title={enabledToggleLabel}
                    onClick={(event) => event.stopPropagation()}
                  >
                    <Switch
                      checked={displayedEnabled}
                      disabled={endpoint.read_only || pendingEnabledStates.has(endpoint.id)}
                      onChange={(event) =>
                        void handleEnabledChange(endpoint, event.target.checked)
                      }
                      aria-label={enabledToggleLabel}
                    />
                  </span>
                </div>

                {endpoint.last_error ? (
                  <div className="callout callout-error" role="alert">
                    <AlertTriangle size={14} />
                    <span>{t("Erro de escuta: {{message}}", { message: endpoint.last_error })}</span>
                  </div>
                ) : null}

                  <div className="platform-tile-facts" aria-label={t("IPs permitidos (CIDR)")}>
                    <span className="muted">
                      {endpoint.allowed_cidrs.length > 0 ? endpoint.allowed_cidrs.join(", ") : t("Todas as origens")}
                      {" · "}
                      {t("{{count}} bloqueadas", { count: endpoint.blocked_connections })}
                    </span>
                  </div>

                <div className="endpoint-tile-bottom">
                  <div className="platform-tile-facts endpoint-capabilities" aria-label={t("Recursos de acesso")}>
                    {capabilities.map((capability) => (
                      <span
                        className="endpoint-capability"
                        key={capability.label}
                        aria-label={`${capability.label} · ${capability.enabled ? "Ligado" : "Desligado"}`}
                      >
                        <span
                          className={`endpoint-capability-indicator ${capability.enabled ? "is-enabled" : "is-disabled"}`}
                          aria-hidden="true"
                        />
                        <span>{capability.label}</span>
                        <span className="endpoint-capability-state">
                          {capability.enabled ? t("Ligado") : t("Desligado")}
                        </span>
                      </span>
                    ))}
                  </div>

                  <div
                    className="subscriptions-row-actions"
                    onClick={(event) => event.stopPropagation()}
                  >
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() => openEditDrawer(endpoint)}
                      disabled={endpoint.read_only}
                      title={endpoint.read_only ? t("O ponto de acesso padrão é definido pela porta do ambiente e não pode ser alterado nem excluído") : t("Editar ponto de acesso")}
                      aria-label={t("Editar ponto de acesso :{{port}}", { port: endpoint.port })}
                    >
                      <Pencil size={14} />
                    </Button>
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() => void handleDelete(endpoint)}
                      disabled={endpoint.read_only || deleteMutation.isPending}
                      title={endpoint.read_only ? t("O ponto de acesso padrão é definido pela porta do ambiente e não pode ser alterado nem excluído") : t("Excluir ponto de acesso")}
                      aria-label={t("Excluir ponto de acesso :{{port}}", { port: endpoint.port })}
                      style={{ color: "var(--delete-btn-color, #c27070)" }}
                    >
                      <Trash2 size={14} />
                    </Button>
                  </div>
                </div>
              </article>
            );
          })}
        </div>

        <OffsetPagination
          page={currentPage}
          totalPages={totalPages}
          totalItems={totalEndpoints}
          pageSize={pageSize}
          pageSizeOptions={PAGE_SIZE_OPTIONS}
          onPageChange={setPage}
          onPageSizeChange={changePageSize}
        />
      </Card>

      {editingEndpoint ? (
        <div
          className="drawer-overlay"
          role="dialog"
          aria-modal="true"
          aria-label={editingEndpoint.read_only ? t("Detalhes do ponto de acesso") : t("Editar ponto de acesso")}
          onClick={() => {
            if (!updateMutation.isPending) {
              closeEditDrawer();
            }
          }}
        >
          <Card className="drawer-panel" onClick={(event) => event.stopPropagation()}>
            <div className="drawer-header">
              <div>
                <h3>{editingEndpoint.port}</h3>
                <p>{editingEndpoint.id}</p>
              </div>
              <div className="drawer-header-actions">
                <Button
                  variant="ghost"
                  size="sm"
                  aria-label={t("Fechar painel de edição")}
                  onClick={closeEditDrawer}
                  disabled={updateMutation.isPending}
                >
                  <X size={16} />
                </Button>
              </div>
            </div>

            <div className="platform-drawer-layout">
              <section className="platform-drawer-section">
                <div className="platform-drawer-section-head">
                  <h4>{t("Configuração do ponto de acesso")}</h4>
                  <p>
                    {editingEndpoint.read_only
                      ? t("O ponto de acesso padrão é definido pela porta do ambiente e não pode ser alterado nem excluído")
                      : t("Altere a porta de escuta e os recursos de acesso e salve.")}
                  </p>
                </div>
                <EndpointForm
                  key={editingEndpoint.id}
                  endpoint={editingEndpoint}
                  endpoints={endpoints}
                  pending={updateMutation.isPending}
                  onClose={closeEditDrawer}
                  onSubmit={submitUpdateEndpoint}
                />
              </section>

              {!editingEndpoint.read_only ? (
                <section className="platform-drawer-section platform-ops-section">
                  <div className="platform-drawer-section-head">
                    <h4>{t("Operações")}</h4>
                  </div>
                  <div className="platform-ops-list">
                    <div className="platform-op-item">
                      <div className="platform-op-copy">
                        <h5>{t("Excluir ponto de acesso")}</h5>
                        <p className="platform-op-hint">{t("Exclua o ponto de acesso e interrompa a escuta. Esta ação não pode ser desfeita.")}</p>
                      </div>
                      <Button
                        variant="danger"
                        onClick={() => void handleDelete(editingEndpoint)}
                        disabled={deleteMutation.isPending}
                      >
                        {deleteMutation.isPending ? t("Excluindo...") : t("Excluir")}
                      </Button>
                    </div>
                  </div>
                </section>
              ) : null}
            </div>
          </Card>
        </div>
      ) : null}

      {createModalOpen ? (
        <div
          className="modal-overlay"
          role="dialog"
          aria-modal="true"
          aria-labelledby="endpoint-create-title"
          onMouseDown={(event) => {
            if (event.target === event.currentTarget && !createMutation.isPending) {
              closeCreateModal();
            }
          }}
        >
          <Card className="modal-card">
            <div className="modal-header">
              <h3 id="endpoint-create-title">{t("Criar ponto de acesso")}</h3>
              <Button
                variant="ghost"
                size="sm"
                onClick={closeCreateModal}
                disabled={createMutation.isPending}
                title={t("Fechar")}
                aria-label={t("Fechar")}
              >
                <X size={16} />
              </Button>
            </div>
            <EndpointForm
              key="create"
              endpoint={null}
              endpoints={endpoints}
              pending={createMutation.isPending}
              onClose={closeCreateModal}
              onSubmit={submitCreateEndpoint}
            />
          </Card>
        </div>
      ) : null}
    </section>
  );
}
