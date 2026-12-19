import { cleanIP } from "../../lib/format";
import { zodResolver } from "@hookform/resolvers/zod";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { ColumnDef } from "@tanstack/react-table";
import { AlertTriangle, ArrowLeft, Info, RefreshCw, Search, Sparkles, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { useForm } from "react-hook-form";
import { useLocation, useNavigate, useParams } from "react-router-dom";
import { Badge } from "../../components/ui/Badge";
import { Button } from "../../components/ui/Button";
import { Card } from "../../components/ui/Card";
import { DataTable } from "../../components/ui/DataTable";
import { Input } from "../../components/ui/Input";
import { OffsetPagination } from "../../components/ui/OffsetPagination";
import { Select } from "../../components/ui/Select";
import { Switch } from "../../components/ui/Switch";
import { Textarea } from "../../components/ui/Textarea";
import { ToastContainer } from "../../components/ui/Toast";
import { useToast } from "../../hooks/useToast";
import { useI18n } from "../../i18n";
import { formatApiErrorMessage } from "../../lib/error-message";
import { readPageSize, savePageSize } from "../../lib/page-size";
import { formatDateTime, formatGoDuration, formatRelativeTime } from "../../lib/time";
import {
  clearAllPlatformLeases,
  deletePlatform,
  deletePlatformLease,
  getPlatform,
  listPlatformLeases,
  resetPlatform,
  updatePlatform,
} from "./api";
import {
  allocationPolicies,
  allocationPolicyLabel,
  emptyAccountBehaviorLabel,
  emptyAccountBehaviors,
  missActionLabel,
  missActions,
} from "./constants";
import {
  defaultPlatformFormValues,
  platformFormSchema,
  platformNameRuleHint,
  platformToFormValues,
  toPlatformUpdateInput,
  type PlatformFormValues,
} from "./formModel";
import { PlatformAccessPanel } from "./PlatformAccessPanel";
import { PlatformMonitorPanel } from "./PlatformMonitorPanel";
import type { PlatformLease } from "./types";

type PlatformDetailTab = "monitor" | "access" | "config" | "ops";

const ZERO_UUID = "00000000-0000-0000-0000-000000000000";
const LEASE_MANAGEMENT_ANCHOR = "platform-lease-management";
const LEASE_SEARCH_DEBOUNCE_MS = 300;
const LEASE_PAGE_SIZE_OPTIONS = [10, 25, 50, 100] as const;
const DETAIL_TABS: Array<{ key: PlatformDetailTab; label: string; hint: string }> = [
  { key: "monitor", label: "Monitoramento", hint: "Tendências de runtime e snapshots da plataforma" },
  { key: "access", label: "Acesso", hint: "Copiar URLs do proxy direto/reverso" },
  { key: "config", label: "Configuração", hint: "Regras de filtro e política de alocação" },
  { key: "ops", label: "Operações", hint: "Operações de redefinir, limpar concessões e excluir" },
];

export function PlatformDetailPage() {
  const { t } = useI18n();
  const { platformId = "" } = useParams();
  const location = useLocation();
  const navigate = useNavigate();
  const [activeTab, setActiveTab] = useState<PlatformDetailTab>("monitor");
  const [leasePage, setLeasePage] = useState(0);
  const [leasePageSize, setLeasePageSize] = useState<number>(() => readPageSize("platform-leases", LEASE_PAGE_SIZE_OPTIONS, LEASE_PAGE_SIZE_OPTIONS[0]));
  const [leaseSearch, setLeaseSearch] = useState("");
  const [debouncedLeaseSearch, setDebouncedLeaseSearch] = useState("");
  const { toasts, showToast, dismissToast } = useToast();
  const queryClient = useQueryClient();
  const formatPlatformMutationError = (error: unknown) => {
    const base = formatApiErrorMessage(error, t);
    if (base.includes("name:")) {
      return `${base}; ${t(platformNameRuleHint)}`;
    }
    return base;
  };

  const platformQuery = useQuery({
    queryKey: ["platform", platformId],
    queryFn: () => getPlatform(platformId),
    enabled: Boolean(platformId),
    refetchInterval: 30_000,
    placeholderData: (previous) => previous,
  });

  const platform = platformQuery.data ?? null;

  const leaseQuery = useQuery({
    queryKey: ["platform-leases", platform?.id, leasePage, leasePageSize, debouncedLeaseSearch],
    queryFn: () => {
      if (!platform) {
        throw new Error("A plataforma não existe ou foi excluída");
      }
      return listPlatformLeases(platform.id, {
        limit: leasePageSize,
        offset: leasePage * leasePageSize,
        account: debouncedLeaseSearch,
        fuzzy: debouncedLeaseSearch ? true : undefined,
        sort_by: "expiry",
        sort_order: "asc",
      });
    },
    enabled: Boolean(platform?.id) && activeTab === "ops",
    refetchInterval: 30_000,
    placeholderData: (previous) => previous,
  });

  const leasesPage = leaseQuery.data ?? {
    items: [],
    total: 0,
    limit: leasePageSize,
    offset: leasePage * leasePageSize,
  };
  const leases = leasesPage.items;
  const isLeasePageTransitioning = leaseQuery.isFetching && leaseQuery.isPlaceholderData;
  const visibleLeases = isLeasePageTransitioning ? [] : leases;
  const leaseTotalPages = Math.max(1, Math.ceil(leasesPage.total / leasePageSize));

  const editForm = useForm<PlatformFormValues>({
    resolver: zodResolver(platformFormSchema),
    defaultValues: defaultPlatformFormValues,
  });
  const detailEmptyAccountBehavior = editForm.watch("reverse_proxy_empty_account_behavior");

  useEffect(() => {
    if (!platform) {
      return;
    }
    editForm.reset(platformToFormValues(platform));
  }, [platform, editForm]);

  useEffect(() => {
    setLeasePage(0);
    setLeaseSearch("");
    setDebouncedLeaseSearch("");
  }, [platformId]);

  useEffect(() => {
    const timeoutID = window.setTimeout(() => {
      setDebouncedLeaseSearch(leaseSearch.trim());
      setLeasePage(0);
    }, LEASE_SEARCH_DEBOUNCE_MS);
    return () => window.clearTimeout(timeoutID);
  }, [leaseSearch]);

  useEffect(() => {
    const maxPage = Math.max(0, Math.ceil(leasesPage.total / leasePageSize) - 1);
    if (leasePage > maxPage) {
      setLeasePage(maxPage);
    }
  }, [leasePage, leasePageSize, leasesPage.total]);

  useEffect(() => {
    const tab = new URLSearchParams(location.search).get("tab");
    if (tab === "ops" || location.hash === `#${LEASE_MANAGEMENT_ANCHOR}`) {
      setActiveTab("ops");
    }
  }, [location.hash, location.search]);

  useEffect(() => {
    if (activeTab !== "ops" || location.hash !== `#${LEASE_MANAGEMENT_ANCHOR}`) {
      return;
    }

    window.requestAnimationFrame(() => {
      document.getElementById(LEASE_MANAGEMENT_ANCHOR)?.scrollIntoView({ block: "start" });
    });
  }, [activeTab, location.hash]);

  const invalidatePlatform = async (id: string) => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ["platforms"] }),
      queryClient.invalidateQueries({ queryKey: ["platform", id] }),
    ]);
  };

  const updateMutation = useMutation({
    mutationFn: async (formData: PlatformFormValues) => {
      if (!platform) {
        throw new Error("A plataforma não existe ou foi excluída");
      }

      return updatePlatform(platform.id, toPlatformUpdateInput(formData));
    },
    onSuccess: async (updated) => {
      await invalidatePlatform(updated.id);
      editForm.reset(platformToFormValues(updated));
      showToast("success", t("Plataforma {{name}} atualizada", { name: updated.name }));
    },
    onError: (error) => {
      showToast("error", formatPlatformMutationError(error));
    },
  });

  const resetMutation = useMutation({
    mutationFn: async () => {
      if (!platform) {
        throw new Error("A plataforma não existe ou foi excluída");
      }
      return resetPlatform(platform.id);
    },
    onSuccess: async (updated) => {
      await invalidatePlatform(updated.id);
      editForm.reset(platformToFormValues(updated));
      showToast("success", t("Plataforma {{name}} redefinida para o padrão", { name: updated.name }));
    },
    onError: (error) => {
      showToast("error", formatPlatformMutationError(error));
    },
  });

  const clearLeasesMutation = useMutation({
    mutationFn: async () => {
      if (!platform) {
        throw new Error("A plataforma não existe ou foi excluída");
      }
      await clearAllPlatformLeases(platform.id);
      return platform;
    },
    onSuccess: async (updated) => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["platform-monitor"] }),
        queryClient.invalidateQueries({ queryKey: ["platform-leases", updated.id] }),
      ]);
      showToast("success", t("Todas as concessões da plataforma {{name}} foram limpas", { name: updated.name }));
    },
    onError: (error) => {
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const releaseLeaseMutation = useMutation({
    mutationFn: async (lease: PlatformLease) => {
      if (!platform) {
        throw new Error("A plataforma não existe ou foi excluída");
      }
      await deletePlatformLease(platform.id, lease.account);
      return lease;
    },
    onSuccess: async (lease) => {
      if (platform) {
        await Promise.all([
          queryClient.invalidateQueries({ queryKey: ["platform-monitor"] }),
          queryClient.invalidateQueries({ queryKey: ["platform-leases", platform.id] }),
        ]);
      }
      showToast("success", t("Concessão da conta {{account}} liberada", { account: lease.account }));
    },
    onError: (error) => {
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const deleteMutation = useMutation({
    mutationFn: async () => {
      if (!platform) {
        throw new Error("A plataforma não existe ou foi excluída");
      }
      await deletePlatform(platform.id);
      return platform;
    },
    onSuccess: async (deleted) => {
      await queryClient.invalidateQueries({ queryKey: ["platforms"] });
      showToast("success", t("Plataforma {{name}} excluída", { name: deleted.name }));
      navigate("/platforms", { replace: true });
    },
    onError: (error) => {
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const onEditSubmit = editForm.handleSubmit(async (values) => {
    await updateMutation.mutateAsync(values);
  });

  const handleDelete = async () => {
    if (!platform) {
      return;
    }
    if (platform.id === ZERO_UUID) {
      return;
    }
    const confirmed = window.confirm(t("Excluir a plataforma {{name}}? Esta ação não pode ser desfeita.", { name: platform.name }));
    if (!confirmed) {
      return;
    }
    await deleteMutation.mutateAsync();
  };

  const handleClearAllLeases = async () => {
    if (!platform) {
      return;
    }
    const confirmed = window.confirm(t("Limpar todas as concessões da plataforma {{name}}?", { name: platform.name }));
    if (!confirmed) {
      return;
    }
    await clearLeasesMutation.mutateAsync();
  };

  const handleReleaseLease = async (lease: PlatformLease) => {
    const confirmed = window.confirm(t("Liberar a concessão da conta {{account}}?", { account: lease.account }));
    if (!confirmed) {
      return;
    }
    await releaseLeaseMutation.mutateAsync(lease);
  };

  const changeLeasePageSize = (next: number) => {
    savePageSize("platform-leases", next);
    setLeasePageSize(next);
    setLeasePage(0);
  };

  const leaseColumns: ColumnDef<PlatformLease>[] = [
    {
      accessorKey: "account",
      header: t("Conta"),
      cell: ({ row }) => (
        <span className="lease-account-cell" title={row.original.account}>
          {row.original.account || "—"}
        </span>
      ),
    },
    {
      id: "node",
      header: t("Saída"),
      cell: ({ row }) => {
        const lease = row.original;
        return (
          <span className="lease-node-cell" title={lease.node_tag || lease.node_hash}>
            <strong>{lease.node_tag || "—"}</strong>
            <small>{lease.node_hash || "—"}</small>
          </span>
        );
      },
    },
    {
      accessorKey: "egress_ip",
      header: t("IP de saída"),
      cell: ({ row }) => cleanIP(row.original.egress_ip),
    },
    {
      accessorKey: "expiry",
      header: t("Expira em"),
      cell: ({ row }) => formatDateTime(row.original.expiry),
    },
    {
      accessorKey: "last_accessed",
      header: t("Último acesso"),
      cell: ({ row }) => formatDateTime(row.original.last_accessed),
    },
    {
      id: "actions",
      header: t("Ações"),
      cell: ({ row }) => {
        const lease = row.original;
        const releasing = releaseLeaseMutation.isPending && releaseLeaseMutation.variables?.account === lease.account;
        return (
          <div className="lease-row-actions" onClick={(event) => event.stopPropagation()}>
            <Button
              variant="ghost"
              size="sm"
              onClick={() => void handleReleaseLease(lease)}
              disabled={releasing || clearLeasesMutation.isPending}
              title={t("Liberar concessão")}
              aria-label={t("Liberar concessão da conta {{account}}", { account: lease.account })}
              style={{ color: "var(--delete-btn-color, #c27070)" }}
            >
              <Trash2 size={14} />
            </Button>
          </div>
        );
      },
    },
  ];

  const stickyTTL = platform ? formatGoDuration(platform.sticky_ttl, t("Padrão")) : t("Padrão");
  const regionCount = platform?.region_filters.length ?? 0;
  const regexCount = platform?.regex_filters.length ?? 0;
  const deleteDisabled = !platform || platform.id === ZERO_UUID || deleteMutation.isPending;

  return (
    <section className="platform-page platform-detail-page">
      <header className="module-header">
        <div>
          <h2>{t("Detalhes da plataforma")}</h2>
          <p className="module-description">{t("Ajuste as políticas da plataforma atual e execute operações de manutenção.")}</p>
        </div>
        <div className="platform-detail-toolbar">
          <Button variant="secondary" size="sm" onClick={() => navigate("/platforms")}>
            <ArrowLeft size={16} />
            {t("Voltar para a lista")}
          </Button>
          <Button variant="secondary" size="sm" onClick={() => platformQuery.refetch()} disabled={!platformId || platformQuery.isFetching}>
            <RefreshCw size={16} className={platformQuery.isFetching ? "spin" : undefined} />
            {t("Atualizar")}
          </Button>
        </div>
      </header>

      <ToastContainer toasts={toasts} onDismiss={dismissToast} />

      {!platformId ? (
        <div className="callout callout-error">
          <AlertTriangle size={14} />
          <span>{t("ID da plataforma ausente; não foi possível carregar os detalhes.")}</span>
        </div>
      ) : null}

      {platformQuery.isError && !platform ? (
        <div className="callout callout-error">
          <AlertTriangle size={14} />
          <span>{formatApiErrorMessage(platformQuery.error, t)}</span>
        </div>
      ) : null}

      {platformQuery.isLoading && !platform ? (
        <Card className="platform-cards-container">
          <p className="muted">{t("Carregando detalhes da plataforma...")}</p>
        </Card>
      ) : null}

      {platform ? (
        <>
          <Card className="platform-directory-card platform-detail-header-card">
            <div className="platform-detail-header-main">
              <div>
                <h3>{platform.name}</h3>
                <p>{platform.id}</p>
              </div>
              <div className="platform-detail-header-meta">
                <Badge variant={platform.id === ZERO_UUID ? "warning" : "success"}>
                  {platform.id === ZERO_UUID ? t("Integrada") : t("Personalizada")}
                </Badge>
                <span>{t("Atualizado em {{time}}", { time: formatRelativeTime(platform.updated_at) })}</span>
              </div>
            </div>
            <div className="platform-detail-header-footer">
              <div className="platform-tile-facts">
                <span className="platform-fact">
                  <span>{t("Região")}</span>
                  <strong>{regionCount}</strong>
                </span>
                <span className="platform-fact">
                  <span>{t("Regex")}</span>
                  <strong>{regexCount}</strong>
                </span>
                <span className="platform-fact">
                  <span>{t("Duração da concessão")}</span>
                  <strong>{stickyTTL}</strong>
                </span>
                <span className="platform-fact">
                  <span>{t("Política")}</span>
                  <strong>{t(allocationPolicyLabel[platform.allocation_policy])}</strong>
                </span>
                <span className="platform-fact">
                  <span>{t("Política de não correspondência")}</span>
                  <strong>{t(missActionLabel[platform.reverse_proxy_miss_action])}</strong>
                </span>
                <span className="platform-fact">
                  <span>{t("Comportamento de conta vazia")}</span>
                  <strong>{t(emptyAccountBehaviorLabel[platform.reverse_proxy_empty_account_behavior])}</strong>
                </span>
                <span className="platform-fact">
                  <span>{t("Disjuntor por falha de requisição")}</span>
                  <strong>{platform.passive_circuit_breaker_disabled ? t("Desligado") : t("Ligado")}</strong>
                </span>
              </div>
            </div>
          </Card>

          <Card className="platform-cards-container platform-detail-main-card">
            <div className="segmented-control platform-detail-tabs" role="tablist" aria-label={t("Seções de detalhes da plataforma")}>
              {DETAIL_TABS.map((tab) => {
                const selected = activeTab === tab.key;
                return (
                  <button
                    key={tab.key}
                    id={`platform-tab-${tab.key}`}
                    type="button"
                    role="tab"
                    aria-selected={selected}
                    aria-controls={`platform-tabpanel-${tab.key}`}
                    className="segmented-control-option platform-detail-tab"
                    title={t(tab.hint)}
                    onClick={() => setActiveTab(tab.key)}
                  >
                    <span>{t(tab.label)}</span>
                  </button>
                );
              })}
            </div>

            {activeTab === "monitor" ? (
              <div
                id="platform-tabpanel-monitor"
                role="tabpanel"
                aria-labelledby="platform-tab-monitor"
                className="platform-detail-panel"
              >
                <PlatformMonitorPanel platform={platform} />
              </div>
            ) : null}

            {activeTab === "access" ? (
              <div
                id="platform-tabpanel-access"
                role="tabpanel"
                aria-labelledby="platform-tab-access"
                className="platform-detail-panel"
              >
                <PlatformAccessPanel platformName={platform.name} />
              </div>
            ) : null}

            {activeTab === "config" ? (
              <section
                id="platform-tabpanel-config"
                role="tabpanel"
                aria-labelledby="platform-tab-config"
                className="platform-detail-tabpanel"
              >
                <div className="platform-drawer-section-head">
                  <h4>{t("Configuração da plataforma")}</h4>
                  <p>{t("Altere as políticas de filtro e de roteamento e salve.")}</p>
                </div>

                <form className="form-grid platform-config-form" onSubmit={onEditSubmit}>
                  <div className="field-group">
                    <label className="field-label" htmlFor="detail-edit-name">
                      {t("Nome")}
                    </label>
                    <Input id="detail-edit-name" invalid={Boolean(editForm.formState.errors.name)} {...editForm.register("name")} />
                    {editForm.formState.errors.name?.message ? (
                      <p className="field-error">{t(editForm.formState.errors.name.message)}</p>
                    ) : null}
                    <p className="muted" style={{ marginTop: 4, fontSize: 12 }}>
                      {t(platformNameRuleHint)}
                    </p>
                  </div>

                  <div className="field-group">
                    <label className="field-label" htmlFor="detail-edit-sticky">
                      {t("Tempo de fixação da concessão")}
                    </label>
                    <Input
                      id="detail-edit-sticky"
                      placeholder={t("ex.: 168h")}
                      invalid={Boolean(editForm.formState.errors.sticky_ttl)}
                      {...editForm.register("sticky_ttl")}
                    />
                  </div>

                  <div className="field-group">
                    <label className="field-label" htmlFor="detail-edit-miss-action">
                      {t("Política de erro ao analisar a conta do proxy reverso")}
                    </label>
                    <Select id="detail-edit-miss-action" {...editForm.register("reverse_proxy_miss_action")}>
                      {missActions.map((item) => (
                        <option key={item} value={item}>
                          {t(missActionLabel[item])}
                        </option>
                      ))}
                    </Select>
                  </div>

                  <div className="field-group">
                    <label className="field-label" htmlFor="detail-edit-policy">
                      {t("Política de alocação de saídas")}
                    </label>
                    <Select id="detail-edit-policy" {...editForm.register("allocation_policy")}>
                      {allocationPolicies.map((item) => (
                        <option key={item} value={item}>
                          {t(allocationPolicyLabel[item])}
                        </option>
                      ))}
                    </Select>
                  </div>

                  <div className="field-group">
                    <label className="field-label" htmlFor="detail-edit-passive-circuit-breaker" style={{ visibility: "hidden" }}>
                      {t("Desativar disjuntor por falha de requisição")}
                    </label>
                    <div className="subscription-switch-item">
                      <label className="subscription-switch-label" htmlFor="detail-edit-passive-circuit-breaker">
                        <span>{t("Desativar disjuntor por falha de requisição")}</span>
                        <span
                          className="subscription-info-icon"
                          title={t("Quando ativado, falhas de requisições de proxy desta plataforma não aumentam o contador do disjuntor das saídas; as sondagens ativas não são afetadas.")}
                          aria-label={t("Quando ativado, falhas de requisições de proxy desta plataforma não aumentam o contador do disjuntor das saídas; as sondagens ativas não são afetadas.")}
                          tabIndex={0}
                        >
                          <Info size={13} />
                        </span>
                      </label>
                      <Switch id="detail-edit-passive-circuit-breaker" {...editForm.register("passive_circuit_breaker_disabled")} />
                    </div>
                  </div>

                  <div className="field-group">
                    <label className="field-label" htmlFor="detail-edit-empty-account-behavior">
                      {t("Comportamento de conta vazia do proxy reverso")}
                    </label>
                    <Select id="detail-edit-empty-account-behavior" {...editForm.register("reverse_proxy_empty_account_behavior")}>
                      {emptyAccountBehaviors.map((item) => (
                        <option key={item} value={item}>
                          {t(emptyAccountBehaviorLabel[item])}
                        </option>
                      ))}
                    </Select>
                  </div>

                  <div
                    className={`account-headers-collapse ${detailEmptyAccountBehavior === "FIXED_HEADER" ? "account-headers-collapse-open" : ""}`}
                    aria-hidden={detailEmptyAccountBehavior !== "FIXED_HEADER"}
                  >
                    <div className="field-group">
                      <label className="field-label" htmlFor="detail-edit-fixed-account-header">
                        {t("Cabeçalhos usados para extrair a Conta (um por linha)")}
                      </label>
                      <Textarea
                        id="detail-edit-fixed-account-header"
                        rows={4}
                        placeholder={t("Um por linha, por exemplo Authorization ou X-Account-Id")}
                        {...editForm.register("reverse_proxy_fixed_account_header")}
                      />
                      {editForm.formState.errors.reverse_proxy_fixed_account_header?.message ? (
                        <p className="field-error">{t(editForm.formState.errors.reverse_proxy_fixed_account_header.message)}</p>
                      ) : null}
                    </div>
                  </div>

                  <div className="field-group">
                    <label className="field-label" htmlFor="detail-edit-regex">
                      {t("Filtros regex de nome da saída")}
                    </label>
                    <Textarea
                      id="detail-edit-regex"
                      rows={6}
                      placeholder={t("Uma expressão regular por linha, por exemplo:\n\nHong Kong\nJapão\n*Dedicado\n!Expirado\n!Inválido\n\nSignificado: selecionar saídas [Dedicado] que contenham [Hong Kong] ou [Japão] e excluir as que contenham [Expirado] ou [Inválido].")}
                      {...editForm.register("regex_filters_text")}
                    />
                    <div className="muted" style={{ marginTop: 4, fontSize: 12 }}>
                      <div>{t("Expressões regulares comuns são combinadas por OU; * no início indica obrigatório; ! no início indica exclusão.")}</div>
                      <div>{t("Dica: use ^<NomeDaLista>/ para filtrar as saídas dessa lista.")}</div>
                    </div>
                  </div>

                  <div className="field-group">
                    <label className="field-label" htmlFor="detail-edit-region">
                      {t("Filtros de região")}
                    </label>
                    <Textarea
                      id="detail-edit-region"
                      rows={6}
                      placeholder={t("Um por linha, ex.: hk / us / !hk")}
                      {...editForm.register("region_filters_text")}
                    />
                    <p className="muted" style={{ marginTop: 4, fontSize: 12 }}>
                      {t("Aceita exclusão: comece a região com ! para excluí-la (ex.: !hk). Pode misturar inclusão e exclusão; o resultado final é primeiro a inclusão e depois a exclusão.")}
                    </p>
                  </div>

                  <div className="platform-config-actions">
                    <Button type="submit" disabled={updateMutation.isPending}>
                      {updateMutation.isPending ? t("Salvando...") : t("Salvar configuração")}
                    </Button>
                  </div>
                </form>
              </section>
            ) : null}

            {activeTab === "ops" ? (
              <div
                id="platform-tabpanel-ops"
                role="tabpanel"
                aria-labelledby="platform-tab-ops"
                className="platform-detail-tabpanel platform-ops-tabpanel"
              >
                <section className="platform-ops-section">
                  <div className="platform-drawer-section-head">
                    <h4>{t("Operações")}</h4>
                    <p>{t("As operações abaixo afetam diretamente esta plataforma. Execute com cuidado.")}</p>
                  </div>

                  <div className="platform-ops-list">
                    <div className="platform-op-item">
                      <div className="platform-op-copy">
                        <h5>{t("Restaurar padrões")}</h5>
                        <p className="platform-op-hint">{t("Restaura as configurações padrão e sobrescreve as alterações atuais.")}</p>
                      </div>
                      <Button variant="secondary" onClick={() => void resetMutation.mutateAsync()} disabled={resetMutation.isPending}>
                        {resetMutation.isPending ? t("Redefinindo...") : t("Restaurar padrões")}
                      </Button>
                    </div>

                    <div className="platform-op-item">
                      <div className="platform-op-copy">
                        <h5>{t("Limpar todas as concessões")}</h5>
                        <p className="platform-op-hint">{t("Limpa imediatamente todas as concessões desta plataforma. A próxima requisição receberá uma nova saída de rede.")}</p>
                      </div>
                      <Button variant="danger" onClick={() => void handleClearAllLeases()} disabled={clearLeasesMutation.isPending}>
                        {clearLeasesMutation.isPending ? t("Limpando...") : t("Limpar todas as concessões")}
                      </Button>
                    </div>

                    <div className="platform-op-item">
                      <div className="platform-op-copy">
                        <h5>{t("Excluir plataforma")}</h5>
                        <p className="platform-op-hint">{t("Exclua permanentemente esta plataforma e sua configuração. Esta ação não pode ser desfeita.")}</p>
                      </div>
                      <Button variant="danger" onClick={() => void handleDelete()} disabled={deleteDisabled}>
                        {deleteMutation.isPending ? t("Excluindo...") : t("Excluir plataforma")}
                      </Button>
                    </div>
                  </div>
                </section>

                <section id={LEASE_MANAGEMENT_ANCHOR} className="platform-lease-section">
                  <div className="platform-drawer-section-head platform-lease-head">
                    <div className="platform-lease-heading">
                      <h4>{t("Gerenciamento de concessões")}</h4>
                      <p>{t("Veja as vinculações de concessão desta plataforma e libere concessões individuais por conta.")}</p>
                    </div>
                    <div className="platform-lease-toolbar">
                      <label className="search-box platform-lease-search" htmlFor="platform-lease-search">
                        <Search size={16} />
                        <Input
                          id="platform-lease-search"
                          type="search"
                          placeholder={t("Buscar contas")}
                          aria-label={t("Buscar contas")}
                          value={leaseSearch}
                          onChange={(event) => setLeaseSearch(event.target.value)}
                        />
                      </label>
                      <Button
                        variant="secondary"
                        size="sm"
                        onClick={() => void leaseQuery.refetch()}
                        disabled={leaseQuery.isFetching}
                      >
                        <RefreshCw size={16} className={leaseQuery.isFetching ? "spin" : undefined} />
                        {t("Atualizar")}
                      </Button>
                    </div>
                  </div>

                  {leaseQuery.isLoading || isLeasePageTransitioning ? <p className="muted">{t("Carregando concessões...")}</p> : null}

                  {leaseQuery.isError ? (
                    <div className="callout callout-error">
                      <AlertTriangle size={14} />
                      <span>{formatApiErrorMessage(leaseQuery.error, t)}</span>
                    </div>
                  ) : null}

                  {!leaseQuery.isLoading && !leaseQuery.isError && !isLeasePageTransitioning && !visibleLeases.length ? (
                    <div className="empty-box">
                      <Sparkles size={16} />
                      <p>{debouncedLeaseSearch ? t("Nenhuma concessão corresponde") : t("Esta plataforma não tem concessões")}</p>
                    </div>
                  ) : null}

                  {visibleLeases.length ? (
                    <DataTable
                      data={visibleLeases}
                      columns={leaseColumns}
                      getRowId={(lease) => lease.account}
                      className="data-table-leases"
                      wrapClassName="platform-lease-table-wrap"
                    />
                  ) : null}

                  <OffsetPagination
                    page={leasePage}
                    totalPages={leaseTotalPages}
                    totalItems={leasesPage.total}
                    pageSize={leasePageSize}
                    pageSizeOptions={LEASE_PAGE_SIZE_OPTIONS}
                    disabled={isLeasePageTransitioning}
                    onPageChange={setLeasePage}
                    onPageSizeChange={changeLeasePageSize}
                  />
                </section>
              </div>
            ) : null}
          </Card>
        </>
      ) : null}
    </section>
  );
}
