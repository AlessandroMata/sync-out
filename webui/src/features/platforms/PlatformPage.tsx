import { zodResolver } from "@hookform/resolvers/zod";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertTriangle, Info, Plus, RefreshCw, Search, Sparkles, X } from "lucide-react";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { useNavigate } from "react-router-dom";
import { Badge } from "../../components/ui/Badge";
import { Button } from "../../components/ui/Button";
import { Card } from "../../components/ui/Card";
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
import { formatGoDuration, formatRelativeTime } from "../../lib/time";
import { createPlatform, listPlatforms } from "./api";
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
  toPlatformCreateInput,
  type PlatformFormValues,
} from "./formModel";
import type { Platform } from "./types";

const ZERO_UUID = "00000000-0000-0000-0000-000000000000";
const EMPTY_PLATFORMS: Platform[] = [];
const PAGE_SIZE_OPTIONS = [12, 24, 48, 96] as const;

export function PlatformPage() {
  const { t } = useI18n();
  const navigate = useNavigate();
  const [search, setSearch] = useState("");
  const [page, setPage] = useState(0);
  const [pageSize, setPageSize] = useState<number>(() => readPageSize("platforms", PAGE_SIZE_OPTIONS, 24));
  const [createModalOpen, setCreateModalOpen] = useState(false);
  const { toasts, showToast, dismissToast } = useToast();

  const queryClient = useQueryClient();
  const formatPlatformMutationError = (error: unknown) => {
    const base = formatApiErrorMessage(error, t);
    if (base.includes("name:")) {
      return `${base}; ${t(platformNameRuleHint)}`;
    }
    return base;
  };

  const platformsQuery = useQuery({
    queryKey: ["platforms", "page", page, pageSize, search],
    queryFn: () =>
      listPlatforms({
        limit: pageSize,
        offset: page * pageSize,
        keyword: search,
      }),
    refetchInterval: 30_000,
    placeholderData: (prev) => prev,
  });

  const platforms = platformsQuery.data?.items ?? EMPTY_PLATFORMS;

  const totalPlatforms = platformsQuery.data?.total ?? 0;
  const totalPages = Math.max(1, Math.ceil(totalPlatforms / pageSize));
  const currentPage = Math.min(page, totalPages - 1);

  const createForm = useForm<PlatformFormValues>({
    resolver: zodResolver(platformFormSchema),
    defaultValues: defaultPlatformFormValues,
  });
  const createEmptyAccountBehavior = createForm.watch("reverse_proxy_empty_account_behavior");

  const createMutation = useMutation({
    mutationFn: createPlatform,
    onSuccess: async (created) => {
      await queryClient.invalidateQueries({ queryKey: ["platforms"] });
      setCreateModalOpen(false);
      createForm.reset();
      showToast("success", t("Plataforma {{name}} criada", { name: created.name }));
      navigate(`/platforms/${created.id}`);
    },
    onError: (error) => {
      showToast("error", formatPlatformMutationError(error));
    },
  });

  const onCreateSubmit = createForm.handleSubmit(async (values) => {
    await createMutation.mutateAsync(toPlatformCreateInput(values));
  });

  const changePageSize = (next: number) => {
    savePageSize("platforms", next);
    setPageSize(next);
    setPage(0);
  };

  return (
    <section className="platform-page">
      <header className="module-header">
        <div>
          <h2>{t("Plataformas")}</h2>
          <p className="module-description">{t("Gerencie centralmente as políticas das plataformas e as regras de alocação de saídas.")}</p>
        </div>
      </header>

      <ToastContainer toasts={toasts} onDismiss={dismissToast} />

      <Card className="platform-list-card platform-directory-card">
        <div className="list-card-header">
          <div>
            <h3>{t("Lista de plataformas")}</h3>
            <p>{t("{{count}} plataformas", { count: totalPlatforms })}</p>
          </div>
          <div style={{ display: "flex", gap: "0.5rem", alignItems: "center" }}>
            <label className="search-box" htmlFor="platform-search" style={{ maxWidth: 200, margin: 0, gap: 6 }}>
              <Search size={16} />
              <Input
                id="platform-search"
                placeholder={t("Buscar plataformas")}
                value={search}
                onChange={(event) => {
                  setSearch(event.target.value);
                  setPage(0);
                }}
                style={{ padding: "6px 10px", borderRadius: 8 }}
              />
            </label>
            <Button
              variant="secondary"
              size="sm"
              onClick={() => setCreateModalOpen(true)}
            >
              <Plus size={16} />
              {t("Criar")}
            </Button>
            <Button
              variant="secondary"
              size="sm"
              onClick={() => platformsQuery.refetch()}
              disabled={platformsQuery.isFetching}
            >
              <RefreshCw size={16} className={platformsQuery.isFetching ? "spin" : undefined} />
              {t("Atualizar")}
            </Button>
          </div>
        </div>
      </Card>

      <Card className="platform-cards-container">
        {platformsQuery.isLoading ? <p className="muted">{t("Carregando dados das plataformas...")}</p> : null}

        {platformsQuery.isError ? (
          <div className="callout callout-error">
            <AlertTriangle size={14} />
            <span>{formatApiErrorMessage(platformsQuery.error, t)}</span>
          </div>
        ) : null}

        {!platformsQuery.isLoading && !platforms.length ? (
          <div className="empty-box">
            <Sparkles size={16} />
            <p>{t("Nenhuma plataforma corresponde")}</p>
          </div>
        ) : null}

        <div className="platform-card-grid">
          {platforms.map((platform) => {
            const regionCount = platform.region_filters.length;
            const regexCount = platform.regex_filters.length;
            const stickyTTL = formatGoDuration(platform.sticky_ttl, t("Padrão"));

            return (
              <button
                key={platform.id}
                type="button"
                className="platform-tile"
                onClick={() => navigate(`/platforms/${platform.id}`)}
              >
                <div className="platform-tile-head">
                  <p>{platform.name}</p>
                  <Badge variant={platform.id === ZERO_UUID ? "warning" : "success"}>
                    {platform.id === ZERO_UUID ? t("Integrada") : t("Personalizada")}
                  </Badge>
                </div>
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
                </div>
                <div className="platform-tile-foot">
                  <span className="platform-tile-meta">
                    {t("{{count}} saídas disponíveis", { count: platform.routable_node_count })}
                  </span>
                  <span className="platform-tile-meta platform-tile-updated">
                    {t("Atualizado em {{time}}", { time: formatRelativeTime(platform.updated_at) })}
                  </span>
                </div>
              </button>
            );
          })}
        </div>

        <OffsetPagination
          page={currentPage}
          totalPages={totalPages}
          totalItems={totalPlatforms}
          pageSize={pageSize}
          pageSizeOptions={PAGE_SIZE_OPTIONS}
          onPageChange={setPage}
          onPageSizeChange={changePageSize}
        />
      </Card>

      {createModalOpen ? (
        <div className="modal-overlay" role="dialog" aria-modal="true">
          <Card className="modal-card">
            <div className="modal-header">
              <h3>{t("Nova plataforma")}</h3>
              <Button variant="ghost" size="sm" aria-label={t("Fechar")} onClick={() => setCreateModalOpen(false)}>
                <X size={16} />
              </Button>
            </div>

            <form className="form-grid" onSubmit={onCreateSubmit}>
              <div className="field-group">
                <label className="field-label" htmlFor="create-name">
                  {t("Nome")}
                </label>
                <Input id="create-name" invalid={Boolean(createForm.formState.errors.name)} {...createForm.register("name")} />
                {createForm.formState.errors.name?.message ? (
                  <p className="field-error">{t(createForm.formState.errors.name.message)}</p>
                ) : null}
                <p className="muted" style={{ marginTop: 4, fontSize: 12 }}>
                  {t(platformNameRuleHint)}
                </p>
              </div>

              <div className="field-group">
                <label className="field-label" htmlFor="create-sticky">
                  {t("Tempo de fixação da concessão (opcional)")}
                </label>
                <Input id="create-sticky" placeholder={t("ex.: 168h")} {...createForm.register("sticky_ttl")} />
              </div>

              <div className="field-group">
                <label className="field-label" htmlFor="create-miss-action">
                  {t("Política de erro ao analisar a conta do proxy reverso")}
                </label>
                <Select id="create-miss-action" {...createForm.register("reverse_proxy_miss_action")}>
                  {missActions.map((item) => (
                    <option key={item} value={item}>
                      {t(missActionLabel[item])}
                    </option>
                  ))}
                </Select>
              </div>

              <div className="field-group">
                <label className="field-label" htmlFor="create-policy">
                  {t("Política de alocação de saídas")}
                </label>
                <Select id="create-policy" {...createForm.register("allocation_policy")}>
                  {allocationPolicies.map((item) => (
                    <option key={item} value={item}>
                      {t(allocationPolicyLabel[item])}
                    </option>
                  ))}
                </Select>
              </div>

              <div className="field-group">
                <label className="field-label" htmlFor="create-passive-circuit-breaker" style={{ visibility: "hidden" }}>
                  {t("Desativar disjuntor por falha de requisição")}
                </label>
                <div className="subscription-switch-item">
                  <label className="subscription-switch-label" htmlFor="create-passive-circuit-breaker">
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
                  <Switch id="create-passive-circuit-breaker" {...createForm.register("passive_circuit_breaker_disabled")} />
                </div>
              </div>

              <div className="field-group">
                <label className="field-label" htmlFor="create-empty-account-behavior">
                  {t("Comportamento de conta vazia do proxy reverso")}
                </label>
                <Select id="create-empty-account-behavior" {...createForm.register("reverse_proxy_empty_account_behavior")}>
                  {emptyAccountBehaviors.map((item) => (
                    <option key={item} value={item}>
                      {t(emptyAccountBehaviorLabel[item])}
                    </option>
                  ))}
                </Select>
              </div>

              <div
                className={`account-headers-collapse ${createEmptyAccountBehavior === "FIXED_HEADER" ? "account-headers-collapse-open" : ""}`}
                aria-hidden={createEmptyAccountBehavior !== "FIXED_HEADER"}
              >
                <div className="field-group">
                  <label className="field-label" htmlFor="create-fixed-account-header">
                    {t("Cabeçalhos usados para extrair a Conta (um por linha)")}
                  </label>
                  <Textarea
                    id="create-fixed-account-header"
                    rows={3}
                    placeholder={t("Um por linha, por exemplo Authorization ou X-Account-Id")}
                    {...createForm.register("reverse_proxy_fixed_account_header")}
                  />
                  {createForm.formState.errors.reverse_proxy_fixed_account_header?.message ? (
                    <p className="field-error">{t(createForm.formState.errors.reverse_proxy_fixed_account_header.message)}</p>
                  ) : null}
                </div>
              </div>

              <div className="field-group">
                <label className="field-label" htmlFor="create-regex">
                  {t("Filtros regex de nome da saída (opcional)")}
                </label>
                <Textarea
                  id="create-regex"
                  rows={4}
                  placeholder={t("Uma expressão regular por linha, por exemplo:\n\nHong Kong\nJapão\n*Dedicado\n!Expirado\n!Inválido\n\nSignificado: selecionar saídas [Dedicado] que contenham [Hong Kong] ou [Japão] e excluir as que contenham [Expirado] ou [Inválido].")}
                  {...createForm.register("regex_filters_text")}
                />
                <div className="muted" style={{ marginTop: 4, fontSize: 12 }}>
                  <div>{t("Expressões regulares comuns são combinadas por OU; * no início indica obrigatório; ! no início indica exclusão.")}</div>
                  <div>{t("Dica: use ^<NomeDaLista>/ para filtrar as saídas dessa lista.")}</div>
                </div>
              </div>

              <div className="field-group">
                <label className="field-label" htmlFor="create-region">
                  {t("Filtros de região (opcional)")}
                </label>
                <Textarea
                  id="create-region"
                  rows={4}
                  placeholder={t("Um por linha, ex.: hk / us / !hk")}
                  {...createForm.register("region_filters_text")}
                />
                <p className="muted" style={{ marginTop: 4, fontSize: 12 }}>
                  {t("Aceita exclusão: comece a região com ! para excluí-la (ex.: !hk). Pode misturar inclusão e exclusão; o resultado final é primeiro a inclusão e depois a exclusão.")}
                </p>
              </div>

              <div className="detail-actions">
                <Button type="submit" disabled={createMutation.isPending}>
                  {createMutation.isPending ? t("Criando...") : t("Criar")}
                </Button>
                <Button variant="secondary" onClick={() => setCreateModalOpen(false)}>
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
