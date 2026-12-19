import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { createColumnHelper } from "@tanstack/react-table";
import { AlertTriangle, Bug, Pencil, Plus, RefreshCw, Search, Sparkles, Trash2, Wand2, X } from "lucide-react";
import { type FormEvent, useCallback, useEffect, useMemo, useState } from "react";
import { Badge } from "../../components/ui/Badge";
import { Button } from "../../components/ui/Button";
import { Card } from "../../components/ui/Card";
import { DataTable } from "../../components/ui/DataTable";
import { Input } from "../../components/ui/Input";
import { Textarea } from "../../components/ui/Textarea";
import { ToastContainer } from "../../components/ui/Toast";
import { useToast } from "../../hooks/useToast";
import { useI18n } from "../../i18n";
import { formatApiErrorMessage } from "../../lib/error-message";
import { deleteRule, listRules, resolveRule, upsertRule } from "./api";
import type { ResolveResult, Rule } from "./types";

const EMPTY_RULES: Rule[] = [];

function parseHeaderList(raw: string): string[] {
  return raw
    .split(/[\n,]/)
    .map((item) => item.trim())
    .filter(Boolean);
}

function getBadgeStyle(text: string): React.CSSProperties {
  let hash = 0;
  for (let i = 0; i < text.length; i++) {
    hash = text.charCodeAt(i) + ((hash << 5) - hash);
  }
  const hue = Math.abs(hash) % 360;
  return {
    color: `hsl(${hue}, 80%, 35%)`,
    backgroundColor: `hsla(${hue}, 80%, 45%, 0.14)`,
  };
}

function RuleHeadersPreview({ rule }: { rule: Rule }) {
  if (!rule.headers.length) {
    return <span className="muted">-</span>;
  }

  const displayHeaders = rule.headers.slice(0, 20);
  const extraCount = rule.headers.length - 20;

  return (
    <div style={{ display: "flex", gap: "4px", flexWrap: "wrap" }}>
      {displayHeaders.map((header) => (
        <Badge key={header} style={getBadgeStyle(header)}>
          {header}
        </Badge>
      ))}
      {extraCount > 0 && <Badge variant="neutral">+{extraCount}</Badge>}
    </div>
  );
}

function isFallbackRule(rule: Rule): boolean {
  return rule.url_prefix === "*";
}

export function RulesPage() {
  const { t } = useI18n();
  const [search, setSearch] = useState("");
  const [selectedPrefix, setSelectedPrefix] = useState("");
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [createModalOpen, setCreateModalOpen] = useState(false);
  const [formPrefix, setFormPrefix] = useState("");
  const [formHeadersRaw, setFormHeadersRaw] = useState("");
  const [createPrefix, setCreatePrefix] = useState("");
  const [createHeadersRaw, setCreateHeadersRaw] = useState("");
  const [resolveModalOpen, setResolveModalOpen] = useState(false);
  const [resolveURL, setResolveURL] = useState("");
  const [resolveOutput, setResolveOutput] = useState<ResolveResult | null>(null);
  const { toasts, showToast, dismissToast } = useToast();

  const queryClient = useQueryClient();

  const rulesQuery = useQuery({
    queryKey: ["header-rules", search],
    queryFn: () => listRules(search),
    refetchInterval: 30_000,
  });

  const rules = rulesQuery.data ?? EMPTY_RULES;

  const selectedRule = useMemo(() => {
    if (!selectedPrefix) {
      return null;
    }
    return rules.find((item) => item.url_prefix === selectedPrefix) ?? null;
  }, [rules, selectedPrefix]);

  const syncFormFromRule = useCallback((rule: Rule) => {
    setFormPrefix(rule.url_prefix);
    setFormHeadersRaw(rule.headers.join("\n"));
    setSelectedPrefix(rule.url_prefix);
  }, []);

  const openDrawerForRule = useCallback((rule: Rule) => {
    syncFormFromRule(rule);
    setDrawerOpen(true);
  }, [syncFormFromRule]);

  const invalidateRules = async () => {
    await queryClient.invalidateQueries({ queryKey: ["header-rules"] });
  };

  const createMutation = useMutation({
    mutationFn: async () => {
      const prefix = createPrefix.trim();
      const headers = parseHeaderList(createHeadersRaw);
      if (!prefix) {
        throw new Error("O prefixo de URL não pode estar vazio");
      }
      if (!headers.length) {
        throw new Error("Os cabeçalhos não podem estar vazios");
      }
      return upsertRule(prefix, headers);
    },
    onSuccess: async (rule) => {
      await invalidateRules();
      setCreateModalOpen(false);
      setCreatePrefix("");
      setCreateHeadersRaw("");
      showToast("success", t("Regra {{prefix}} criada", { prefix: rule.url_prefix }));
    },
    onError: (error) => {
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const updateMutation = useMutation({
    mutationFn: async () => {
      const prefix = formPrefix.trim();
      const headers = parseHeaderList(formHeadersRaw);
      if (!prefix) {
        throw new Error("O prefixo de URL não pode estar vazio");
      }
      if (!headers.length) {
        throw new Error("Os cabeçalhos não podem estar vazios");
      }
      return upsertRule(prefix, headers);
    },
    onSuccess: async (rule) => {
      await invalidateRules();
      syncFormFromRule(rule);
      showToast("success", t("Regra {{prefix}} salva", { prefix: rule.url_prefix }));
    },
    onError: (error) => {
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const deleteMutation = useMutation({
    mutationFn: async (prefix: string) => {
      await deleteRule(prefix);
      return prefix;
    },
    onSuccess: async (prefix) => {
      await invalidateRules();
      if (selectedPrefix === prefix) {
        setSelectedPrefix("");
        setDrawerOpen(false);
      }
      showToast("success", t("Regra {{prefix}} excluída", { prefix }));
    },
    onError: (error) => {
      showToast("error", formatApiErrorMessage(error, t));
    },
  });
  const deleteRuleMutateAsync = deleteMutation.mutateAsync;
  const isDeletePending = deleteMutation.isPending;

  const resolveMutation = useMutation({
    mutationFn: async () => {
      const targetURL = resolveURL.trim();
      if (!targetURL) {
        throw new Error("Informe uma URL");
      }
      return resolveRule(targetURL);
    },
    onSuccess: (result) => {
      setResolveOutput(result);
    },
    onError: (error) => {
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const handleDelete = useCallback(async (rule: Rule) => {
    if (isFallbackRule(rule)) {
      showToast("error", 'A regra de fallback "*" não pode ser excluída');
      return;
    }
    const confirmed = window.confirm(t("Excluir a regra {{prefix}}?", { prefix: rule.url_prefix }));
    if (!confirmed) {
      return;
    }
    await deleteRuleMutateAsync(rule.url_prefix);
  }, [deleteRuleMutateAsync, showToast, t]);

  const handleUpdateSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    void updateMutation.mutateAsync();
  };

  const handleCreateSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    void createMutation.mutateAsync();
  };

  useEffect(() => {
    if (!drawerOpen && !resolveModalOpen && !createModalOpen) {
      return;
    }

    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") {
        return;
      }
      if (createModalOpen) {
        setCreateModalOpen(false);
        return;
      }
      if (resolveModalOpen) {
        setResolveModalOpen(false);
        return;
      }
      setDrawerOpen(false);
    };

    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [createModalOpen, drawerOpen, resolveModalOpen]);

  const col = useMemo(() => createColumnHelper<Rule>(), []);

  const ruleColumns = useMemo(
    () => [
      col.accessor("url_prefix", {
        header: t("Prefixo de URL"),
        cell: (info) => <span title={info.getValue()}>{info.getValue()}</span>,
      }),
      col.display({
        id: "headers",
        header: t("Cabeçalhos"),
        cell: (info) => <RuleHeadersPreview rule={info.row.original} />,
      }),
      col.display({
        id: "actions",
        header: t("Ações"),
        cell: (info) => {
          const rule = info.row.original;
          return (
            <div className="subscriptions-row-actions" onClick={(event) => event.stopPropagation()}>
              <Button size="sm" variant="ghost" onClick={() => openDrawerForRule(rule)} title={t("Editar")}>
                <Pencil size={14} />
              </Button>
              <Button
                size="sm"
                variant="ghost"
                onClick={() => void handleDelete(rule)}
                disabled={isDeletePending || isFallbackRule(rule)}
                title={isFallbackRule(rule) ? t('A regra de fallback "*" não pode ser excluída') : t("Excluir")}
                style={{ color: "var(--delete-btn-color, #c27070)" }}
              >
                <Trash2 size={14} />
              </Button>
            </div>
          );
        },
      }),
    ],
    [col, handleDelete, isDeletePending, openDrawerForRule, t]
  );

  return (
    <section className="rules-page">
      <header className="module-header">
        <div>
          <h2>{t("Regras de cabeçalho")}</h2>
          <p className="module-description">{t("Configure regras de cabeçalho por endereço e teste antes de aplicar.")}</p>
        </div>
      </header>

      <ToastContainer toasts={toasts} onDismiss={dismissToast} />

      <Card className="platform-list-card platform-directory-card rules-list-card">
        <div className="list-card-header">
          <div>
            <h3>{t("Lista de regras")}</h3>
            <p>{t("{{count}} itens", { count: rules.length })}</p>
          </div>
          <div style={{ display: "flex", gap: "0.5rem", alignItems: "center" }}>
            <label className="search-box" htmlFor="rules-search" style={{ maxWidth: 200, margin: 0, gap: 6 }}>
              <Search size={16} />
              <Input
                id="rules-search"
                placeholder={t("Buscar regras")}
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                style={{ padding: "6px 10px", borderRadius: 8 }}
              />
            </label>
            <Button variant="secondary" size="sm" onClick={() => setCreateModalOpen(true)}>
              <Plus size={16} />
              {t("Criar")}
            </Button>
            <Button variant="secondary" size="sm" onClick={() => setResolveModalOpen(true)}>
              <Bug size={16} />
              {t("Depuração")}
            </Button>
            <Button
              variant="secondary"
              size="sm"
              onClick={() => void rulesQuery.refetch()}
              disabled={rulesQuery.isFetching}
            >
              <RefreshCw size={16} className={rulesQuery.isFetching ? "spin" : undefined} />
              {t("Atualizar")}
            </Button>
          </div>
        </div>
      </Card>

      <Card className="platform-cards-container subscriptions-table-card rules-table-card">
        {rulesQuery.isLoading ? <p className="muted">{t("Carregando regras...")}</p> : null}

        {rulesQuery.isError ? (
          <div className="callout callout-error">
            <AlertTriangle size={14} />
            <span>{formatApiErrorMessage(rulesQuery.error, t)}</span>
          </div>
        ) : null}

        {!rulesQuery.isLoading && !rules.length ? (
          <div className="empty-box">
            <Sparkles size={16} />
            <p>{t("Nenhuma regra corresponde")}</p>
          </div>
        ) : null}

        {rules.length ? (
          <DataTable
            data={rules}
            columns={ruleColumns}
            onRowClick={openDrawerForRule}
            getRowId={(r) => r.url_prefix}
            className="data-table-rules"
          />
        ) : null}
      </Card>

      {drawerOpen ? (
        <div className="drawer-overlay" role="dialog" aria-modal="true" aria-label={t("Gaveta de edição de regra")} onClick={() => setDrawerOpen(false)}>
          <Card className="drawer-panel" onClick={(event) => event.stopPropagation()}>
            <div className="drawer-header">
              <div>
                <h3>{selectedRule?.url_prefix || t("Editor de regras")}</h3>
                <p>{t("Editar regra atual")}</p>
              </div>
              <div className="drawer-header-actions">
                <Button variant="ghost" size="sm" onClick={() => setDrawerOpen(false)}>
                  <X size={16} />
                </Button>
              </div>
            </div>

            <div className="platform-drawer-layout">
              <section className="platform-drawer-section">
                <div className="platform-drawer-section-head">
                  <h4>{t("Editor de regras")}</h4>
                  <p>{t("Altere o prefixo de URL e os cabeçalhos e salve.")}</p>
                </div>

                <form className="form-grid single-column" onSubmit={handleUpdateSubmit}>
                  <div className="field-group">
                    <label className="field-label" htmlFor="rule-prefix">
                      {t("Prefixo de URL")}
                    </label>
                    <Input
                      id="rule-prefix"
                      placeholder={t("ex.: api.example.com/v1")}
                      value={formPrefix}
                      onChange={(event) => setFormPrefix(event.target.value)}
                    />
                  </div>

                  <div className="field-group">
                    <label className="field-label" htmlFor="rule-headers">
                      {t("Cabeçalhos")}
                    </label>
                    <Textarea
                      id="rule-headers"
                      rows={5}
                      placeholder={t("Um cabeçalho por linha, ex.: Authorization")}
                      value={formHeadersRaw}
                      onChange={(event) => setFormHeadersRaw(event.target.value)}
                    />
                  </div>
                  <div className="detail-actions" style={{ justifyContent: "flex-end" }}>
                    <Button type="submit" disabled={updateMutation.isPending}>
                      <Wand2 size={14} />
                      {updateMutation.isPending ? t("Salvando...") : t("Salvar regra")}
                    </Button>
                  </div>
                </form>
              </section>

              {selectedRule ? (
                <section className="platform-drawer-section platform-ops-section">
                  <div className="platform-drawer-section-head">
                    <h4>{t("Operações")}</h4>
                  </div>
                  <div className="platform-ops-list">
                    <article className="platform-op-item">
                      <div className="platform-op-copy">
                        <h5>{t("Excluir regra")}</h5>
                        <p className="platform-op-hint">
                          {isFallbackRule(selectedRule)
                            ? t('A regra de fallback "*" só pode ser editada, não excluída.')
                            : t("Após a exclusão, esta regra deixará de valer.")}
                        </p>
                      </div>
                      <Button
                        variant="danger"
                        onClick={() => void handleDelete(selectedRule)}
                        disabled={deleteMutation.isPending || isFallbackRule(selectedRule)}
                      >
                        {t("Excluir")}
                      </Button>
                    </article>
                  </div>
                </section>
              ) : null}
            </div>
          </Card>
        </div>
      ) : null}

      {resolveModalOpen ? (
        <div className="modal-overlay" role="dialog" aria-modal="true" aria-label={t("Teste de regras")}>
          <Card className="modal-card rules-resolve-modal-card">
            <div className="modal-header">
              <div>
                <h3>{t("Teste de regras")}</h3>
                <p>{t("Informe uma URL para ver a regra correspondente e os cabeçalhos.")}</p>
              </div>
              <Button variant="ghost" size="sm" onClick={() => setResolveModalOpen(false)}>
                <X size={16} />
              </Button>
            </div>

            <div className="rules-resolve-modal-body">
              <div className="field-group">
                <label className="field-label" htmlFor="resolve-url">
                  {t("Endereço de destino")}
                </label>
                <Input
                  id="resolve-url"
                  placeholder="https://api.example.com/v1/orders/123"
                  value={resolveURL}
                  onChange={(event) => setResolveURL(event.target.value)}
                />
              </div>

              <div className="detail-actions">
                <Button
                  variant="secondary"
                  onClick={() => void resolveMutation.mutateAsync()}
                  disabled={resolveMutation.isPending}
                >
                  {resolveMutation.isPending ? t("Testando...") : t("Iniciar teste")}
                </Button>
              </div>

              {resolveOutput ? (
                <div className="resolve-result">
                  <p>
                    <strong>{t("Prefixo correspondente:")}</strong> {resolveOutput.matched_url_prefix || t("Nenhum")}
                  </p>
                  <div className="resolve-headers">
                    <strong>{t("Cabeçalhos correspondentes:")}</strong>
                    {resolveOutput.headers?.length ? (
                      <div className="resolve-badges">
                        {resolveOutput.headers.map((header) => (
                          <Badge key={header} style={getBadgeStyle(header)}>
                            {header}
                          </Badge>
                        ))}
                      </div>
                    ) : (
                      <p className="muted">{t("Nenhum")}</p>
                    )}
                  </div>
                </div>
              ) : null}
            </div>
          </Card>
        </div>
      ) : null}

      {createModalOpen ? (
        <div className="modal-overlay" role="dialog" aria-modal="true">
          <Card className="modal-card">
            <div className="modal-header">
              <h3>{t("Nova regra")}</h3>
              <Button variant="ghost" size="sm" onClick={() => setCreateModalOpen(false)}>
                <X size={16} />
              </Button>
            </div>

            <form className="form-grid single-column" onSubmit={handleCreateSubmit}>
              <div className="field-group">
                <label className="field-label" htmlFor="create-rule-prefix">
                  {t("Prefixo de URL")}
                </label>
                <Input
                  id="create-rule-prefix"
                  placeholder={t("ex.: api.example.com/v1")}
                  value={createPrefix}
                  onChange={(event) => setCreatePrefix(event.target.value)}
                />
              </div>

              <div className="field-group">
                <label className="field-label" htmlFor="create-rule-headers">
                  {t("Cabeçalhos")}
                </label>
                <Textarea
                  id="create-rule-headers"
                  rows={5}
                  placeholder={t("Um cabeçalho por linha, ex.: Authorization")}
                  value={createHeadersRaw}
                  onChange={(event) => setCreateHeadersRaw(event.target.value)}
                />
              </div>
              <div className="detail-actions" style={{ justifyContent: "flex-end" }}>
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
