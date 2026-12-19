import { createPortal } from "react-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { createColumnHelper } from "@tanstack/react-table";
import { AlertTriangle, Eraser, Globe, MoreHorizontal, Plug, RefreshCw, Sparkles, X, Zap } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { useLocation } from "react-router-dom";
import { Badge } from "../../components/ui/Badge";
import { Button } from "../../components/ui/Button";
import { DataTable } from "../../components/ui/DataTable";
import { Card } from "../../components/ui/Card";
import { Input } from "../../components/ui/Input";
import { OffsetPagination } from "../../components/ui/OffsetPagination";
import { Select } from "../../components/ui/Select";
import { ToastContainer } from "../../components/ui/Toast";
import { useToast } from "../../hooks/useToast";
import { cleanIP, EMPTY } from "../../lib/format";
import { useI18n } from "../../i18n";
import { formatApiErrorMessage } from "../../lib/error-message";
import { readPageSize, savePageSize } from "../../lib/page-size";
import { formatDateTime, formatRelativeTime } from "../../lib/time";
import { listPlatforms } from "../platforms/api";
import type { Platform } from "../platforms/types";
import { addPoolNodes, listPools } from "../pools/api";
import { PoolBadge, PoolsBar } from "../pools/PoolsBar";
import { listSubscriptions } from "../subscriptions/api";
import { getNode, listNodes, probeEgress, probeLatency, reconnectAllNodes, reconnectNode, trocarIP, updateNodeRouting } from "./api";
import type { NodeSummary } from "./types";
import { getAllRegions, getRegionName } from "./regions";
import type { NodeListFilters, NodeSortBy, SortOrder } from "./types";

function FalhasSerie({ serie }: { serie?: { hora: string; sucessos: number; falhas: number }[] }) {
  if (!serie?.length) return <p>{EMPTY}</p>;
  const max = Math.max(1, ...serie.map((p) => p.falhas + p.sucessos));
  return (
    <div style={{ display: "flex", alignItems: "flex-end", gap: 2, height: 40 }}>
      {serie.map((p) => (
        <div
          key={p.hora}
          title={`${new Date(p.hora).toLocaleString("pt-BR")}: ${p.falhas} falhas, ${p.sucessos} sucessos`}
          style={{ flex: 1, height: 40, display: "flex", flexDirection: "column", justifyContent: "flex-end" }}
        >
          <div style={{ height: `${(p.falhas / max) * 100}%`, background: "#dc2626" }} />
          <div style={{ height: `${(p.sucessos / max) * 100}%`, background: "#16a34a", opacity: 0.5 }} />
        </div>
      ))}
    </div>
  );
}

type NodeStatusFilter = "all" | "healthy" | "circuit_open" | "error" | "disabled";
type NodeDisplayStatus = "healthy" | "circuit_open" | "pending_test" | "error" | "disabled";
type ProbeAction = "egress" | "latency";

type NodeFilterDraft = {
  platform_id: string;
  subscription_id: string;
  tag_keyword: string;
  region: string;
  egress_ip: string;
  status: NodeStatusFilter;
};

const defaultFilterDraft: NodeFilterDraft = {
  platform_id: "",
  subscription_id: "",
  tag_keyword: "",
  region: "",
  egress_ip: "",
  status: "all",
};

const EGRESS_TIPOS = ["vpn", "datacenter", "residencial", "isp"];
const PAGE_SIZE_OPTIONS = [20, 50, 100, 200, 500, 1000, 2000, 5000] as const;
const EMPTY_PLATFORMS: Platform[] = [];
const NODE_FILTER_ITEM_STYLE: CSSProperties = {
  flex: "1 1 120px",
  minWidth: "80px",
  display: "flex",
  flexDirection: "column",
  gap: "0.25rem",
};
const NODE_FILTER_CONTROL_STYLE: CSSProperties = {
  width: "100%",
  padding: "4px 8px",
  fontSize: "0.875rem",
  minHeight: "32px",
  height: "32px",
};

function parseBoolParam(value: string | null): boolean | undefined {
  if (value === null) {
    return undefined;
  }

  const normalized = value.trim().toLowerCase();
  if (normalized === "true" || normalized === "1") {
    return true;
  }
  if (normalized === "false" || normalized === "0") {
    return false;
  }

  return undefined;
}

function parseStatusParam(value: string | null): NodeStatusFilter | undefined {
  if (value === null) {
    return undefined;
  }

  const normalized = value.trim().toLowerCase();
  if (normalized === "all" || normalized === "healthy" || normalized === "circuit_open" || normalized === "error" || normalized === "disabled") {
    return normalized;
  }

  return undefined;
}

function statusFromQuery(params: URLSearchParams): NodeStatusFilter {
  const explicitStatus = parseStatusParam(params.get("status"));
  if (explicitStatus) {
    return explicitStatus;
  }

  const hasOutbound = parseBoolParam(params.get("has_outbound"));
  const circuitOpen = parseBoolParam(params.get("circuit_open"));
  const enabled = parseBoolParam(params.get("enabled"));

  if (enabled === false) {
    return "disabled";
  }

  if (hasOutbound === false) {
    return "error";
  }
  if (hasOutbound === true && circuitOpen === true) {
    return "circuit_open";
  }
  if (hasOutbound === true && circuitOpen === false) {
    return "healthy";
  }

  return "all";
}

function trimQueryValue(params: URLSearchParams, key: string): string {
  return params.get(key)?.trim() ?? "";
}

function draftFromQuery(search: string): NodeFilterDraft {
  const params = new URLSearchParams(search);
  const tagKeyword = trimQueryValue(params, "tag_keyword") || trimQueryValue(params, "tag");

  return {
    platform_id: trimQueryValue(params, "platform_id"),
    subscription_id: trimQueryValue(params, "subscription_id"),
    tag_keyword: tagKeyword,
    region: trimQueryValue(params, "region").toUpperCase(),
    egress_ip: trimQueryValue(params, "egress_ip"),
    status: statusFromQuery(params),
  };
}



function draftToActiveFilters(draft: NodeFilterDraft): NodeListFilters {
  let circuit_open: boolean | undefined = undefined;
  let has_outbound: boolean | undefined = undefined;
  let enabled: boolean | undefined = undefined;

  switch (draft.status) {
    case "healthy":
      enabled = true;
      has_outbound = true;
      circuit_open = false;
      break;
    case "circuit_open":
      enabled = true;
      has_outbound = true;
      circuit_open = true;
      break;
    case "error":
      enabled = true;
      has_outbound = false;
      break;
    case "disabled":
      enabled = false;
      break;
    case "all":
    default:
      break;
  }

  return {
    platform_id: draft.platform_id,
    subscription_id: draft.subscription_id,
    tag_keyword: draft.tag_keyword,
    region: draft.region,
    egress_ip: draft.egress_ip,
    enabled,
    circuit_open,
    has_outbound,
  };
}

function firstTag(node: { display_tag?: string; tags: { tag: string }[] }): string {
  if (node.display_tag && node.display_tag.trim()) {
    return node.display_tag;
  }
  if (!node.tags.length) {
    return "—";
  }
  return node.tags[0].tag;
}

function hasReferenceLatency(node: NodeSummary): node is NodeSummary & { reference_latency_ms: number } {
  return typeof node.reference_latency_ms === "number";
}

function isPendingTestNode(node: NodeSummary): boolean {
  return Boolean(node.circuit_open_since) && node.failure_count === 0;
}

function getNodeDisplayStatus(node: NodeSummary): NodeDisplayStatus {
  if (!node.enabled) {
    return "disabled";
  }
  if (!node.has_outbound) {
    return "error";
  }
  if (isPendingTestNode(node)) {
    return "pending_test";
  }
  if (node.circuit_open_since) {
    return "circuit_open";
  }
  return "healthy";
}

function referenceLatencyColor(latencyMs: number): string {
  if (!Number.isFinite(latencyMs)) {
    return "var(--text-secondary)";
  }
  if (latencyMs <= 400) {
    return "var(--success)";
  }
  if (latencyMs <= 1000) {
    return "var(--warning)";
  }
  return "var(--danger)";
}

function displayableReferenceLatencyMs(node: NodeSummary): number | null {
  if (getNodeDisplayStatus(node) !== "healthy") {
    return null;
  }
  if (!hasReferenceLatency(node)) {
    return null;
  }
  return node.reference_latency_ms;
}


function formatLatency(value: number): string {
  if (!Number.isFinite(value)) {
    return "—";
  }
  return `${value.toFixed(0)} ms`;
}

function sortIndicator(active: boolean, order: SortOrder): string {
  if (!active) {
    return "↕";
  }
  return order === "asc" ? "▲" : "▼";
}

function regionToFlag(region: string | undefined): string {
  if (!region || region.length !== 2) {
    return region || "—";
  }
  const code = region.toUpperCase();
  const flag = String.fromCodePoint(...[...code].map((c) => c.charCodeAt(0) + 127397));
  const name = getRegionName(code);
  return name ? `${flag} ${code} (${name})` : `${flag} ${code}`;
}

function formatRate(bytesPerSec: number): string {
  if (bytesPerSec >= 1024 * 1024) return `${(bytesPerSec / 1024 / 1024).toFixed(1)} MB/s`;
  if (bytesPerSec >= 1024) return `${(bytesPerSec / 1024).toFixed(0)} KB/s`;
  return `${bytesPerSec} B/s`;
}

type MenuAberto = { id: string; top: number; right: number } | null;

// O estado de "menu aberto" vive na página (por id da saída): a tabela é refeita a cada
// atualização automática e o menu não pode fechar por causa disso.
function RowMenu({
  id,
  menu,
  setMenu,
  items,
}: {
  id: string;
  menu: MenuAberto;
  setMenu: (m: MenuAberto) => void;
  items: { label: string; icon: ReactNode; onClick: () => void; disabled?: boolean }[];
}) {
  const aberto = menu?.id === id;
  return (
    <div className="row-menu" onClick={(event) => event.stopPropagation()}>
      <Button
        size="sm"
        variant="ghost"
        aria-label="Ações"
        title="Ações"
        onClick={(event) => {
          if (aberto) return setMenu(null);
          event.nativeEvent.stopImmediatePropagation();
          const r = event.currentTarget.getBoundingClientRect();
          setMenu({ id, top: r.bottom + 4, right: window.innerWidth - r.right });
        }}
      >
        <MoreHorizontal size={16} />
      </Button>
      {aberto && menu ? createPortal(
        <div className="row-menu-pop" style={{ top: menu.top, right: menu.right }} onClick={(event) => event.stopPropagation()}>
          {items.map((it) => (
            <button key={it.label} type="button" disabled={it.disabled} onClick={() => { setMenu(null); it.onClick(); }}>
              {it.icon}
              {it.label}
            </button>
          ))}
        </div>,
        document.body,
      ) : null}
    </div>
  );
}

function RoutingNumberInput({
  value,
  min,
  max,
  title,
  onSave,
}: {
  value: number;
  min: number;
  max: number;
  title: string;
  onSave: (next: number) => void;
}) {
  const [draft, setDraft] = useState(String(value));
  useEffect(() => setDraft(String(value)), [value]);
  const commit = () => {
    const next = Number(draft);
    if (!Number.isInteger(next) || next < min || next > max) {
      setDraft(String(value));
      return;
    }
    if (next !== value) {
      onSave(next);
    }
  };
  return (
    <Input
      type="number"
      min={min}
      max={max}
      title={title}
      value={draft}
      style={{ width: 56 }}
      onChange={(e) => setDraft(e.target.value)}
      onBlur={commit}
      onKeyDown={(e) => {
        if (e.key === "Enter") {
          e.currentTarget.blur();
        }
      }}
    />
  );
}

export function NodesPage() {
  const [menu, setMenu] = useState<MenuAberto>(null);
  useEffect(() => {
    if (!menu) return;
    const fechar = () => setMenu(null);
    const tecla = (e: KeyboardEvent) => { if (e.key === "Escape") setMenu(null); };
    window.addEventListener("click", fechar);
    window.addEventListener("resize", fechar);
    window.addEventListener("keydown", tecla);
    return () => {
      window.removeEventListener("click", fechar);
      window.removeEventListener("resize", fechar);
      window.removeEventListener("keydown", tecla);
    };
  }, [menu]);
  const { locale, t } = useI18n();
  const location = useLocation();
  const [draftFilters, setDraftFilters] = useState<NodeFilterDraft>(() => draftFromQuery(location.search));
  const [activeFilters, setActiveFilters] = useState<NodeListFilters>(() =>
    draftToActiveFilters(draftFromQuery(location.search))
  );
  const [sortBy, setSortBy] = useState<NodeSortBy>("tag");
  const [sortOrder, setSortOrder] = useState<SortOrder>("asc");
  const [checked, setChecked] = useState<string[]>([]);
  const [movePool, setMovePool] = useState("");
  const [poolFilter, setPoolFilter] = useState("");
  const poolsQuery = useQuery({ queryKey: ["pools"], queryFn: listPools });
  const poolList = poolsQuery.data ?? [];
  const [page, setPage] = useState(0);
  const [pageSize, setPageSize] = useState<number>(() => readPageSize("nodes", PAGE_SIZE_OPTIONS, 200));
  const [selectedNodeHash, setSelectedNodeHash] = useState("");
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [pendingEgressHashes, setPendingEgressHashes] = useState<Set<string>>(() => new Set());
  const [pendingLatencyHashes, setPendingLatencyHashes] = useState<Set<string>>(() => new Set());
  const { toasts, showToast, dismissToast } = useToast();
  const pendingEgressHashesRef = useRef<Set<string>>(new Set());
  const pendingLatencyHashesRef = useRef<Set<string>>(new Set());

  const queryClient = useQueryClient();

  const allRegions = useMemo(() => getAllRegions(), [locale]);

  const platformsQuery = useQuery({
    queryKey: ["platforms", "all"],
    queryFn: async () => {
      const data = await listPlatforms({
        limit: 100000,
        offset: 0,
      });
      return data.items;
    },
    staleTime: 60_000,
  });
  const platforms = platformsQuery.data ?? EMPTY_PLATFORMS;

  const subscriptionsQuery = useQuery({
    queryKey: ["subscriptions", "all"],
    queryFn: async () => {
      const data = await listSubscriptions({
        limit: 100000,
        offset: 0,
      });
      return data.items;
    },
    staleTime: 60_000,
  });
  const subscriptions = subscriptionsQuery.data ?? [];

  const nodesQuery = useQuery({
    queryKey: ["nodes", activeFilters, poolFilter, sortBy, sortOrder, page, pageSize],
    queryFn: () =>
      listNodes({
        ...activeFilters,
        pool: poolFilter,
        sort_by: sortBy,
        sort_order: sortOrder,
        limit: pageSize,
        offset: page * pageSize,
      }),
    refetchInterval: 3_000,
    placeholderData: (prev) => prev,
  });

  const nodesPage = nodesQuery.data ?? {
    items: [],
    total: 0,
    limit: pageSize,
    offset: page * pageSize,
    unique_egress_ips: 0,
    unique_healthy_egress_ips: 0,
  };
  const nodes = nodesPage.items;
  // IPs de egress repetidos entre saídas da página (mesmo IP quebra o teto por IP)
  const ipsRepetidos = useMemo(() => {
    const cont = new Map<string, number>();
    for (const n of nodes) if (n.egress_ip) cont.set(n.egress_ip, (cont.get(n.egress_ip) ?? 0) + 1);
    return new Set([...cont].filter(([, c]) => c > 1).map(([ip]) => ip));
  }, [nodes]);

  const totalPages = Math.max(1, Math.ceil(nodesPage.total / pageSize));

  const selectedNode = useMemo(() => {
    if (!selectedNodeHash) {
      return null;
    }
    return nodes.find((item) => item.node_hash === selectedNodeHash) ?? null;
  }, [nodes, selectedNodeHash]);

  const selectedHash = selectedNode?.node_hash || "";

  const nodeDetailQuery = useQuery({
    queryKey: ["node", selectedHash],
    queryFn: () => getNode(selectedHash),
    enabled: Boolean(selectedHash) && drawerOpen,
    refetchInterval: 30_000,
  });

  const detailNode = nodeDetailQuery.data ?? selectedNode;
  const drawerVisible = drawerOpen && Boolean(detailNode);

  useEffect(() => {
    if (!drawerVisible) {
      return;
    }

    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") {
        return;
      }
      setDrawerOpen(false);
    };

    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [drawerVisible]);

  const openDrawer = (hash: string) => {
    setSelectedNodeHash(hash);
    setDrawerOpen(true);
  };

  const refreshNodes = async () => {
    await queryClient.invalidateQueries({ queryKey: ["nodes"] });
    if (selectedHash) {
      await queryClient.invalidateQueries({ queryKey: ["node", selectedHash] });
    }
  };

  const reconnectMutation = useMutation({
    mutationFn: async (hash: string) => reconnectNode(hash),
    onSuccess: async (result) => {
      await refreshNodes();
      showToast("success", t("Reconexão concluída: IP de saída={{ip}}", { ip: result.egress_ip || "—" }));
    },
    onError: async (error) => {
      await refreshNodes();
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const nordSubIds = useMemo(
    () => new Set((subscriptionsQuery.data ?? []).filter((s) => s.source_type === "nordvpn" || (s as { provedor?: string }).provedor === "nordvpn").map((s) => s.id)),
    [subscriptionsQuery.data],
  );
  const isNordNode = (n: NodeSummary) => n.tags.some((tag) => nordSubIds.has(tag.subscription_id));

  const trocarIPMutation = useMutation({
    mutationFn: async (hash: string) => trocarIP(hash),
    onSuccess: async (result) => {
      await refreshNodes();
      showToast("success", t("IP trocado: {{old}} → {{new}}", { old: result.ip_antigo || "—", new: result.ip_novo || "—" }));
    },
    onError: async (error) => {
      await refreshNodes();
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const routingMutation = useMutation({
    mutationFn: async (v: { hash: string; patch: { priority?: number; weight?: number; tipo?: string; pool?: string } }) =>
      updateNodeRouting(v.hash, v.patch),
    onSuccess: async () => {
      await refreshNodes();
    },
    onError: async (error) => {
      await refreshNodes();
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const moveMutation = useMutation({
    mutationFn: async (v: { pool: string; hashes: string[] }) => {
      if (v.pool) {
        await addPoolNodes(v.pool, v.hashes);
      } else {
        await Promise.all(v.hashes.map((h) => updateNodeRouting(h, { pool: "" })));
      }
    },
    onSuccess: async () => {
      setChecked([]);
      await refreshNodes();
      await queryClient.invalidateQueries({ queryKey: ["pools"] });
    },
    onError: async (error) => {
      await refreshNodes();
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const reconnectAllMutation = useMutation({
    mutationFn: reconnectAllNodes,
    onSuccess: async (result) => {
      await refreshNodes();
      showToast("success", t("{{count}} saídas reconectadas", { count: result.reconnected }));
    },
    onError: (error) => showToast("error", formatApiErrorMessage(error, t)),
  });

  const probeEgressMutation = useMutation({
    mutationFn: async (hash: string) => probeEgress(hash),
    onSuccess: async (result) => {
      await refreshNodes();
      showToast(
        "success",
        t("Sondagem de saída concluída: IP de saída={{ip}}, região={{region}}, latência={{latency}}", {
          ip: result.egress_ip || "—",
          region: result.region || "—",
          latency: formatLatency(result.latency_ewma_ms),
        })
      );
    },
    onError: async (error) => {
      await refreshNodes();
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const probeLatencyMutation = useMutation({
    mutationFn: async (hash: string) => probeLatency(hash),
    onSuccess: async (result) => {
      await refreshNodes();
      showToast("success", t("Sondagem de latência concluída: latência={{latency}}", { latency: formatLatency(result.latency_ewma_ms) }));
    },
    onError: async (error) => {
      await refreshNodes();
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const markProbePending = (hash: string, action: ProbeAction): boolean => {
    if (action === "egress") {
      if (pendingEgressHashesRef.current.has(hash)) {
        return false;
      }
      const next = new Set(pendingEgressHashesRef.current);
      next.add(hash);
      pendingEgressHashesRef.current = next;
      setPendingEgressHashes(next);
      return true;
    }

    if (pendingLatencyHashesRef.current.has(hash)) {
      return false;
    }
    const next = new Set(pendingLatencyHashesRef.current);
    next.add(hash);
    pendingLatencyHashesRef.current = next;
    setPendingLatencyHashes(next);
    return true;
  };

  const clearProbePending = (hash: string, action: ProbeAction) => {
    if (action === "egress") {
      if (!pendingEgressHashesRef.current.has(hash)) {
        return;
      }
      const next = new Set(pendingEgressHashesRef.current);
      next.delete(hash);
      pendingEgressHashesRef.current = next;
      setPendingEgressHashes(next);
      return;
    }

    if (!pendingLatencyHashesRef.current.has(hash)) {
      return;
    }
    const next = new Set(pendingLatencyHashesRef.current);
    next.delete(hash);
    pendingLatencyHashesRef.current = next;
    setPendingLatencyHashes(next);
  };

  const isProbePending = (hash: string, action: ProbeAction): boolean =>
    action === "egress" ? pendingEgressHashes.has(hash) : pendingLatencyHashes.has(hash);

  const runProbeEgress = async (hash: string) => {
    if (!markProbePending(hash, "egress")) {
      return;
    }
    try {
      await probeEgressMutation.mutateAsync(hash);
    } catch {
      // Mutation callbacks already surface the failure to the user.
    } finally {
      clearProbePending(hash, "egress");
    }
  };

  const runProbeLatency = async (hash: string) => {
    if (!markProbePending(hash, "latency")) {
      return;
    }
    try {
      await probeLatencyMutation.mutateAsync(hash);
    } catch {
      // Mutation callbacks already surface the failure to the user.
    } finally {
      clearProbePending(hash, "latency");
    }
  };

  const handleFilterChange = (key: keyof NodeFilterDraft, value: string) => {
    setDraftFilters((prev) => {
      const next = { ...prev, [key]: value };
      setActiveFilters(draftToActiveFilters(next));
      setSelectedNodeHash("");
      setDrawerOpen(false);
      setPage(0);
      return next;
    });
  };

  const resetFilters = () => {
    setDraftFilters(defaultFilterDraft);
    setActiveFilters(draftToActiveFilters(defaultFilterDraft));
    setSelectedNodeHash("");
    setDrawerOpen(false);
    setPage(0);
  };

  const changeSort = (target: NodeSortBy) => {
    if (sortBy === target) {
      setSortOrder((prev) => (prev === "asc" ? "desc" : "asc"));
    } else {
      setSortBy(target);
      setSortOrder("asc");
    }
    setPage(0);
  };

  const changePageSize = (next: number) => {
    savePageSize("nodes", next);
    setPageSize(next);
    setPage(0);
  };

  const col = createColumnHelper<NodeSummary>();
  const tipoLabel = (v: string) => (v === "datacenter" ? t("Datacenter") : v === "residencial" ? t("Residencial") : v.toUpperCase());

  const nodeColumns = [
    col.display({
      id: "sel",
      header: () => (
        <input
          type="checkbox"
          aria-label={t("Saídas selecionadas")}
          checked={nodes.length > 0 && nodes.every((n) => checked.includes(n.node_hash))}
          onChange={(event) => setChecked(event.target.checked ? nodes.map((n) => n.node_hash) : [])}
          onClick={(event) => event.stopPropagation()}
        />
      ),
      cell: (info) => {
        const h = info.row.original.node_hash;
        return (
          <input
            type="checkbox"
            checked={checked.includes(h)}
            onChange={() => setChecked((cur) => (cur.includes(h) ? cur.filter((x) => x !== h) : [...cur, h]))}
            onClick={(event) => event.stopPropagation()}
          />
        );
      },
    }),
    col.accessor("numero", {
      id: "numero",
      header: () => (
        <button type="button" className="table-sort-btn" onClick={() => changeSort("numero")}>
          #
          <span>{sortIndicator(sortBy === "numero", sortOrder)}</span>
        </button>
      ),
      cell: (info) => <span style={{ whiteSpace: "nowrap" }}>#{info.getValue()}</span>,
    }),
    col.accessor((row) => firstTag(row), {
      id: "tag",
      header: () => (
        <button type="button" className="table-sort-btn" onClick={() => changeSort("tag")}>
          {t("Nome da saída")}
          <span>{sortIndicator(sortBy === "tag", sortOrder)}</span>
        </button>
      ),
      cell: (info) => {
        const node = info.row.original;
        const relayName = node.relay_node_tag || node.relay_node_hash;
        return (
          <div className="nodes-tag-cell">
            <span title={info.getValue() as string}>{regionToFlag(node.region)} {info.getValue() as string}</span>
            {node.chain_proxy && (
              <small title={relayName || t("Não atribuída")}>
                {t("Retransmissão: ")}
                {relayName || <em>{t("Não atribuída")}</em>}
              </small>
            )}
          </div>
        );
      },
    }),
    col.accessor("region", {
      meta: { cls: "col-lo" },
      header: () => (
        <button type="button" className="table-sort-btn" onClick={() => changeSort("region")}>
          {t("Região")}
          <span>{sortIndicator(sortBy === "region", sortOrder)}</span>
        </button>
      ),
      cell: (info) => {
        const val = info.getValue() || EMPTY;
        return (
          <div style={{ whiteSpace: "nowrap" }} title={regionToFlag(info.getValue())}>
            {val}
          </div>
        );
      },
    }),
    col.accessor("egress_ip", {
      header: t("IP de saída"),
      cell: (info) => {
        const probe = cleanIP(info.getValue());
        const conta = info.row.original.ip_conta;
        const val = conta ? conta.ip : probe;
        return (
          <div style={{ maxWidth: "100px", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }} title={conta ? `${t("IP da conta")} ${conta.conta} (${conta.origem}) · probe ${probe}` : val}>
            {val}
            {info.row.original.unico === false ? (
              <Badge variant="danger" style={{ marginLeft: 4 }}>IP repetido</Badge>
            ) : (
              !conta && ipsRepetidos.has(info.getValue() ?? "") && (
                <Badge variant="warning" style={{ marginLeft: 4 }}>IP repetido</Badge>
              )
            )}
          </div>
        );
      },
    }),
    col.display({
      id: "active_connections",
      meta: {},
      header: t("Conexões"),
      cell: (info) => {
        const n = info.row.original.active_connections ?? 0;
        return <span style={{ fontWeight: n > 0 ? 600 : 400 }}>{n}</span>;
      },
    }),
    col.display({
      id: "traffic",
      meta: { cls: "col-md col-trafego" },
      header: t("Tráfego"),
      cell: (info) => {
        const node = info.row.original;
        const rx = node.rx_bytes_per_sec ?? 0;
        const tx = node.tx_bytes_per_sec ?? 0;
        const busy = rx + tx > 0;
        return (
          <span className="trafego" style={{ color: busy ? "var(--success, #16a34a)" : undefined }} title={`↓ ${formatRate(rx)} ↑ ${formatRate(tx)}`}>
            <span>↓ {formatRate(rx)}</span>
            <span>↑ {formatRate(tx)}</span>
          </span>
        );
      },
    }),
    col.display({
      id: "reference_latency_ms",
      meta: { cls: "col-lo" },
      header: t("Latência"),
      cell: (info) => {
        const node = info.row.original;
        const latencyMs = displayableReferenceLatencyMs(node);
        if (latencyMs === null) {
          return EMPTY;
        }
        return (
          <span style={{ color: referenceLatencyColor(latencyMs), fontWeight: 600 }}>
            {formatLatency(latencyMs)}
          </span>
        );
      },
    }),
    col.accessor("last_latency_probe_attempt", {
      meta: { cls: "col-xl" },
      header: t("Última sondagem"),
      cell: (info) => formatRelativeTime(info.getValue()),
    }),
    col.accessor("priority", {
      meta: { cls: "col-md" },
      header: () => (
        <button type="button" className="table-sort-btn" onClick={() => changeSort("priority")}>
          {t("Prioridade")}
          <span>{sortIndicator(sortBy === "priority", sortOrder)}</span>
        </button>
      ),
      cell: (info) => (
        <RoutingNumberInput
          value={info.getValue()}
          min={0}
          max={65535}
          title={t("Prioridade (menor = preferida, 0-65535)")}
          onSave={(priority) => routingMutation.mutate({ hash: info.row.original.node_hash, patch: { priority } })}
        />
      ),
    }),
    col.accessor("tipo", {
      meta: { cls: "col-lo" },
      header: t("Tipo de saída"),
      cell: (info) => (
        <Select
          value={info.getValue() || "datacenter"}
          aria-label={t("Tipo de saída")}
          onChange={(event) => routingMutation.mutate({ hash: info.row.original.node_hash, patch: { tipo: event.target.value } })}
        >
          {EGRESS_TIPOS.map((v) => (
            <option key={v} value={v}>{tipoLabel(v)}</option>
          ))}
        </Select>
      ),
    }),
    col.accessor("pool", {
      id: "pool",
      meta: { cls: "col-md" },
      header: () => (
        <button type="button" className="table-sort-btn" onClick={() => changeSort("pool")}>
          {t("Pool")}
          <span>{sortIndicator(sortBy === "pool", sortOrder)}</span>
        </button>
      ),
      cell: (info) => (
        <div>
          <PoolBadge nome={info.getValue()} cor={poolList.find((p) => p.nome === info.getValue())?.cor} />
          <Select
            value={info.getValue()}
            aria-label={t("Pool")}
            onChange={(event) => routingMutation.mutate({ hash: info.row.original.node_hash, patch: { pool: event.target.value } })}
          >
            <option value="">{t("Sem pool")}</option>
            {poolList.map((p) => (
              <option key={p.nome} value={p.nome}>{p.nome}</option>
            ))}
          </Select>
        </div>
      ),
    }),
    col.accessor("weight", {
      meta: { cls: "col-lo" },
      header: t("Peso"),
      cell: (info) => (
        <RoutingNumberInput
          value={info.getValue()}
          min={1}
          max={1000}
          title={t("Peso (proporção dentro da mesma prioridade, 1-1000)")}
          onSave={(weight) => routingMutation.mutate({ hash: info.row.original.node_hash, patch: { weight } })}
        />
      ),
    }),
    col.accessor("falhas_24h", {
      meta: {},
      header: () => (
        <button type="button" className="table-sort-btn" onClick={() => changeSort("falhas_24h")}>
          Falhas 24h
          <span>{sortIndicator(sortBy === "falhas_24h", sortOrder)}</span>
        </button>
      ),
      cell: (info) => {
        const node = info.row.original;
        const taxa = node.taxa_falha_24h ?? 0;
        const cor = taxa >= 0.1 ? "#dc2626" : taxa >= 0.02 ? "#ca8a04" : "#16a34a";
        const dica = [
          `Consecutivas: ${node.falhas_consecutivas}`,
          `Última hora: ${node.falhas_1h}`,
          `Última falha: ${node.ultima_falha_em ? formatRelativeTime(node.ultima_falha_em) : "nunca"}`,
          `Último erro: ${node.ultimo_erro || "-"}`,
        ].join("\n");
        if (!node.has_outbound) return EMPTY;
        return (
          <span style={{ color: cor, whiteSpace: "nowrap" }} title={dica}>
            {node.falhas_24h} ({(taxa * 100).toFixed(1)}%)
          </span>
        );
      },
    }),
    col.display({
      id: "status",
      header: t("Status"),
      cell: (info) => {
        const node = info.row.original;
        const status = getNodeDisplayStatus(node);
        if (status === "disabled") return <Badge variant="neutral">{t("Desativado")}</Badge>;
        if (status === "error") return <Badge variant="danger">{t("Erro")}</Badge>;
        if (status === "pending_test") return <Badge variant="muted">{t("Aguardando teste")}</Badge>;
        if (status === "circuit_open") return <Badge variant="warning">{t("Circuito aberto")}</Badge>;
        return <Badge variant="success">{t("Saudável")}</Badge>;
      },
    }),
    col.accessor("created_at", {
      meta: { cls: "col-xl" },
      header: () => (
        <button type="button" className="table-sort-btn" onClick={() => changeSort("created_at")}>
          {t("Criado em")}
          <span>{sortIndicator(sortBy === "created_at", sortOrder)}</span>
        </button>
      ),
      cell: (info) => {
        const val = formatDateTime(info.getValue());
        if (val === EMPTY) return val;
        const parts = val.split(" ");
        if (parts.length >= 2) {
          return (
            <div className="logs-cell-stack">
              <span>{parts[0]}</span>
              <small>{parts.slice(1).join(" ")}</small>
            </div>
          );
        }
        return val;
      },
    }),
    col.display({
      id: "actions",
      header: t("Ações"),
      cell: (info) => {
        const node = info.row.original;
        return (
          <RowMenu
            id={node.node_hash}
            menu={menu}
            setMenu={setMenu}
            items={[
              { label: t("Disparar sondagem de saída"), icon: <Globe size={14} />, onClick: () => void runProbeEgress(node.node_hash), disabled: isProbePending(node.node_hash, "egress") },
              { label: t("Reconectar"), icon: <Plug size={14} />, onClick: () => reconnectMutation.mutate(node.node_hash), disabled: reconnectMutation.isPending && reconnectMutation.variables === node.node_hash },
              ...(isNordNode(node)
                ? [{
                    label: t("Trocar IP"),
                    icon: <RefreshCw size={14} />,
                    disabled: trocarIPMutation.isPending,
                    onClick: () => {
                      const name = node.display_tag || node.node_hash;
                      if (window.confirm(t("Trocar o servidor NordVPN do node {{name}}? O IP de saída muda e os leases migram para o novo servidor.", { name }))) {
                        trocarIPMutation.mutate(node.node_hash);
                      }
                    },
                  }]
                : []),
              { label: t("Disparar sondagem de latência"), icon: <Zap size={14} />, onClick: () => void runProbeLatency(node.node_hash), disabled: isProbePending(node.node_hash, "latency") },
            ]}
          />
        );
      },
    }),
  ];

  return (
    <section className="nodes-page">
      <header className="module-header">
        <div>
          <h2>{t("Pools de saídas")}</h2>
          <p className="module-description">{t("Localize rapidamente saídas anormais e sonde-as.")}</p>
        </div>
      </header>

      <ToastContainer toasts={toasts} onDismiss={dismissToast} />

      <PoolsBar selected={poolFilter} onSelect={(nome) => { setPoolFilter(nome); setPage(0); setChecked([]); }} />

      <Card className="filter-card platform-list-card platform-directory-card">
        <div className="list-card-header">
          <div>
            <h3>{t("Lista de saídas")}</h3>
            <p>{t("{{total}} saídas, {{healthy}} IPs saudáveis", { total: nodesPage.total, healthy: nodesPage.unique_healthy_egress_ips })}</p>
          </div>

          <div
            className="nodes-inline-filters"
          >
            <div style={NODE_FILTER_ITEM_STYLE}>
              <label htmlFor="node-tag-keyword" style={{ fontSize: "0.75rem", color: "var(--text-secondary)" }}>
                {t("Nome da saída")}
              </label>
              <Input
                id="node-tag-keyword"
                value={draftFilters.tag_keyword}
                onChange={(event) => handleFilterChange("tag_keyword", event.target.value)}
                placeholder={t("Busca aproximada")}
                style={NODE_FILTER_CONTROL_STYLE}
              />
            </div>

            <div style={NODE_FILTER_ITEM_STYLE}>
              <label htmlFor="node-platform-id" style={{ fontSize: "0.75rem", color: "var(--text-secondary)" }}>
                {t("Roteada por esta plataforma")}
              </label>
              <Select
                id="node-platform-id"
                value={draftFilters.platform_id}
                onChange={(event) => handleFilterChange("platform_id", event.target.value)}
                style={NODE_FILTER_CONTROL_STYLE}
              >
                <option value="">{t("Sem limite")}</option>
                {platforms.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name}
                  </option>
                ))}
              </Select>
            </div>

            <div style={NODE_FILTER_ITEM_STYLE}>
              <label htmlFor="node-subscription-id" style={{ fontSize: "0.75rem", color: "var(--text-secondary)" }}>
                {t("Desta lista de saídas")}
              </label>
              <Select
                id="node-subscription-id"
                value={draftFilters.subscription_id}
                onChange={(event) => handleFilterChange("subscription_id", event.target.value)}
                style={NODE_FILTER_CONTROL_STYLE}
              >
                <option value="">{t("Todos")}</option>
                {subscriptions.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name}
                  </option>
                ))}
              </Select>
            </div>

            <div style={NODE_FILTER_ITEM_STYLE}>
              <label htmlFor="node-region" style={{ fontSize: "0.75rem", color: "var(--text-secondary)" }}>
                {t("Região")}
              </label>
              <Select
                id="node-region"
                value={draftFilters.region}
                onChange={(event) => handleFilterChange("region", event.target.value)}
                style={NODE_FILTER_CONTROL_STYLE}
              >
                <option value="">{t("Todos")}</option>
                {allRegions.map((r) => (
                  <option key={r.code} value={r.code}>
                    {r.name}
                  </option>
                ))}
              </Select>
            </div>

            <div style={NODE_FILTER_ITEM_STYLE}>
              <label htmlFor="node-egress-ip" style={{ fontSize: "0.75rem", color: "var(--text-secondary)" }}>
                {t("IP de saída")}
              </label>
              <Input
                id="node-egress-ip"
                value={draftFilters.egress_ip}
                onChange={(event) => handleFilterChange("egress_ip", event.target.value)}
                placeholder="IP / CIDR"
                style={NODE_FILTER_CONTROL_STYLE}
              />
            </div>

            <div style={NODE_FILTER_ITEM_STYLE}>
              <label htmlFor="node-status" style={{ fontSize: "0.75rem", color: "var(--text-secondary)" }}>
                {t("Status")}
              </label>
              <Select
                id="node-status"
                value={draftFilters.status}
                onChange={(event) => handleFilterChange("status", event.target.value)}
                style={NODE_FILTER_CONTROL_STYLE}
              >
                <option value="all">{t("Todos")}</option>
                <option value="healthy">{t("Saudável")}</option>
                <option value="circuit_open">{t("Circuito aberto / aguardando teste")}</option>
                <option value="error">{t("Erro")}</option>
                <option value="disabled">{t("Desativado")}</option>
              </Select>
            </div>

            <div className="nodes-filter-actions">
              <Button size="sm" variant="secondary" onClick={refreshNodes} disabled={nodesQuery.isFetching} style={{ minHeight: "32px", height: "32px", padding: "0 0.75rem", display: "flex", alignItems: "center", gap: "0.25rem" }}>
                <RefreshCw size={16} className={nodesQuery.isFetching ? "spin" : undefined} />
                {t("Atualizar")}
              </Button>
              <Button size="sm" variant="secondary" onClick={() => reconnectAllMutation.mutate()} disabled={reconnectAllMutation.isPending} style={{ minHeight: "32px", height: "32px", padding: "0 0.75rem", display: "flex", alignItems: "center", gap: "0.25rem" }}>
                <Plug size={16} />
                {reconnectAllMutation.isPending ? t("Reconectando...") : t("Reconectar todas")}
              </Button>
              <Button size="sm" variant="secondary" onClick={resetFilters} style={{ minHeight: "32px", height: "32px", padding: "0 0.75rem", display: "flex", alignItems: "center", gap: "0.25rem" }}>
                <Eraser size={16} />
                {t("Redefinir")}
              </Button>
            </div>
          </div>
        </div>
      </Card>

      <Card className="nodes-table-card platform-cards-container subscriptions-table-card">
        {nodesQuery.isLoading ? <p className="muted">{t("Carregando dados das saídas...")}</p> : null}

        {nodesQuery.isError ? (
          <div className="callout callout-error">
            <AlertTriangle size={14} />
            <span>{formatApiErrorMessage(nodesQuery.error, t)}</span>
          </div>
        ) : null}

        {!nodesQuery.isLoading && !nodes.length ? (
          <div className="empty-box">
            <Sparkles size={16} />
            <p>{t("Nenhuma saída corresponde")}</p>
          </div>
        ) : null}

        {checked.length ? (
          <div className="row-gap-sm">
            <span>{t("Saídas selecionadas")}: {checked.length}</span>
            <Select value={movePool} aria-label={t("Mover para pool")} onChange={(event) => setMovePool(event.target.value)}>
              <option value="">{t("Sem pool")}</option>
              {poolList.map((p) => (
                <option key={p.nome} value={p.nome}>{p.nome}</option>
              ))}
            </Select>
            <Button disabled={moveMutation.isPending} onClick={() => moveMutation.mutate({ pool: movePool, hashes: checked })}>
              {t("Mover para pool")}
            </Button>
          </div>
        ) : null}

        {nodes.length ? (
          <DataTable
            data={nodes}
            columns={nodeColumns}
            onRowClick={(node) => openDrawer(node.node_hash)}
            getRowId={(node) => node.node_hash}
          />
        ) : null}

        <OffsetPagination
          page={page}
          totalPages={totalPages}
          totalItems={nodesPage.total}
          pageSize={pageSize}
          pageSizeOptions={PAGE_SIZE_OPTIONS}
          onPageChange={setPage}
          onPageSizeChange={changePageSize}
        />
      </Card>

      {drawerVisible && detailNode ? (
        <div
          className="drawer-overlay"
          role="dialog"
          aria-modal="true"
          aria-label={t("Detalhes da saída {{name}}", { name: firstTag(detailNode) })}
          onClick={() => setDrawerOpen(false)}
        >
          <Card className="drawer-panel" onClick={(event) => event.stopPropagation()}>
            <div className="drawer-header">
              <div>
                <h3>{firstTag(detailNode)}</h3>
                <p>{detailNode.node_hash}</p>
              </div>
              <div className="drawer-header-actions">
                <Button
                  variant="ghost"
                  size="sm"
                  aria-label={t("Fechar painel de detalhes")}
                  onClick={() => setDrawerOpen(false)}
                >
                  <X size={16} />
                </Button>
              </div>
            </div>

            <div className="platform-drawer-layout">
              <section className="platform-drawer-section">
                <div className="platform-drawer-section-head">
                  <h4>{t("Status da saída")}</h4>
                  <p>{t("Saída de rede, status das sondagens e histórico de falhas da saída.")}</p>
                </div>

                <div className="stats-grid">
                  <div>
                    <span>{t("Criado em")}</span>
                    <p>{formatDateTime(detailNode.created_at)}</p>
                  </div>
                  <div>
                    <span>Falhas consecutivas</span>
                    <p>{!detailNode.has_outbound ? EMPTY : detailNode.falhas_consecutivas}</p>
                  </div>
                  <div>
                    <span>Falhas por hora (24h)</span>
                    <FalhasSerie serie={detailNode.serie_24h} />
                  </div>
                  <div>
                    <span>{t("Prioridade")}</span>
                    <RoutingNumberInput
                      value={detailNode.priority}
                      min={0}
                      max={65535}
                      title={t("Prioridade (menor = preferida, 0-65535)")}
                      onSave={(priority) => routingMutation.mutate({ hash: detailNode.node_hash, patch: { priority } })}
                    />
                  </div>
                  <div>
                    <span>{t("Peso")}</span>
                    <RoutingNumberInput
                      value={detailNode.weight}
                      min={1}
                      max={1000}
                      title={t("Peso (proporção dentro da mesma prioridade, 1-1000)")}
                      onSave={(weight) => routingMutation.mutate({ hash: detailNode.node_hash, patch: { weight } })}
                    />
                  </div>
                  <div>
                    <span>{t("Status")}</span>
                    <div>
                      {(() => {
                        const status = getNodeDisplayStatus(detailNode);
                        return (
                          <div style={{ display: "flex", alignItems: "baseline", gap: "4px", flexWrap: "wrap" }}>
                            {status === "error" ? (
                              <Badge variant="danger">{t("Erro")}</Badge>
                            ) : status === "disabled" ? (
                              <Badge variant="neutral">{t("Desativado")}</Badge>
                            ) : status === "pending_test" ? (
                              <Badge variant="muted">{t("Aguardando teste")}</Badge>
                            ) : status === "circuit_open" ? (
                              <Badge variant="warning">{t("Circuito aberto")}</Badge>
                            ) : (
                              <Badge variant="success">{t("Saudável")}</Badge>
                            )}
                            {(status === "circuit_open" || status === "pending_test") && detailNode.circuit_open_since ? (
                              <span
                                style={{
                                  fontSize: "11px",
                                  color: "var(--text-muted)",
                                  fontWeight: "normal",
                                }}
                              >
                                ({formatRelativeTime(detailNode.circuit_open_since)})
                              </span>
                            ) : null}
                          </div>
                        );
                      })()}
                    </div>
                  </div>
                  <div>
                    <span>{t("Saída / Região")}</span>
                    <p>
                      {detailNode.egress_ip || "—"} / {regionToFlag(detailNode.region)}
                    </p>
                  </div>
                  <div>
                    <span>{t("Latência de referência")}</span>
                    {(() => {
                      const latencyMs = displayableReferenceLatencyMs(detailNode);
                      if (latencyMs === null) {
                        return <p>-</p>;
                      }
                      return <p style={{ color: referenceLatencyColor(latencyMs) }}>{formatLatency(latencyMs)}</p>;
                    })()}
                  </div>
                  <div>
                    <span>{t("Última sondagem")}</span>
                    <p>{formatDateTime(detailNode.last_latency_probe_attempt || "")}</p>
                  </div>
                </div>

                {detailNode.last_error ? (
                  <div className="callout callout-error">{t("Erro recente: {{message}}", { message: detailNode.last_error })}</div>
                ) : null}
              </section>

              <section className="platform-drawer-section">
                <div className="platform-drawer-section-head">
                  <h4>{t("Apelido da saída")}</h4>
                </div>
                {!detailNode.tags.length ? (
                  <p className="muted">{t("Sem informação de nome da saída")}</p>
                ) : (
                  <div className="tag-list">
                    {detailNode.tags.map((tag) => (
                      <div key={`${tag.subscription_id}:${tag.tag}`} className="tag-item">
                        <p>{tag.tag}</p>
                        <span>{tag.subscription_name}</span>
                        <code>{tag.subscription_id}</code>
                      </div>
                    ))}
                  </div>
                )}
              </section>

              <section className="platform-drawer-section platform-ops-section">
                <div className="platform-drawer-section-head">
                  <h4>{t("Operações")}</h4>
                </div>
                <div className="platform-ops-list">
                  <div className="platform-op-item">
                    <div className="platform-op-copy">
                      <h5>{t("Sondagem de saída")}</h5>
                      <p className="platform-op-hint">{t("Verificar o IP de saída atual da saída.")}</p>
                    </div>
                    <Button
                      variant="secondary"
                      onClick={() => void runProbeEgress(detailNode.node_hash)}
                      disabled={isProbePending(detailNode.node_hash, "egress")}
                    >
                      {isProbePending(detailNode.node_hash, "egress") ? t("Sondando...") : t("Disparar sondagem de saída")}
                    </Button>
                  </div>
                  <div className="platform-op-item">
                    <div className="platform-op-copy">
                      <h5>{t("Reconectar")}</h5>
                      <p className="platform-op-hint">{t("Derruba e recria o outbound da saída (túnel VPN) e depois verifica o IP de saída.")}</p>
                    </div>
                    <Button
                      variant="secondary"
                      onClick={() => reconnectMutation.mutate(detailNode.node_hash)}
                      disabled={reconnectMutation.isPending}
                    >
                      {reconnectMutation.isPending ? t("Reconectando...") : t("Reconectar")}
                    </Button>
                  </div>
                  <div className="platform-op-item">
                    <div className="platform-op-copy">
                      <h5>{t("Sondagem de latência")}</h5>
                      <p className="platform-op-hint">{t("Sondar a latência de rede das saídas.")}</p>
                    </div>
                    <Button
                      variant="secondary"
                      onClick={() => void runProbeLatency(detailNode.node_hash)}
                      disabled={isProbePending(detailNode.node_hash, "latency")}
                    >
                      {isProbePending(detailNode.node_hash, "latency") ? t("Sondando...") : t("Disparar sondagem de latência")}
                    </Button>
                  </div>
                </div>
              </section>
            </div>
          </Card>
        </div>
      ) : null}
    </section>
  );
}
