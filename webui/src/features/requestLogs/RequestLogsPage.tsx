import { cleanIP } from "../../lib/format";
import { useQuery } from "@tanstack/react-query";
import { createColumnHelper } from "@tanstack/react-table";
import { AlertTriangle, Eraser, Info, RefreshCw, Sparkles, X } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { Badge } from "../../components/ui/Badge";
import { Button } from "../../components/ui/Button";
import { Card } from "../../components/ui/Card";
import { DataTable } from "../../components/ui/DataTable";
import { CursorPagination } from "../../components/ui/CursorPagination";
import { Input } from "../../components/ui/Input";
import { Select } from "../../components/ui/Select";
import { ToastContainer } from "../../components/ui/Toast";
import { useToast } from "../../hooks/useToast";
import { useI18n } from "../../i18n";
import { getCurrentLocale } from "../../i18n/locale";
import { formatBytes } from "../../lib/bytes";
import { formatApiErrorMessage } from "../../lib/error-message";
import { readPageSize, savePageSize } from "../../lib/page-size";
import { formatDateTime } from "../../lib/time";
import { getSystemConfig } from "../systemConfig/api";
import { getRequestLog, getRequestLogPayloads, listRequestLogs } from "./api";
import type { RequestLogItem, RequestLogListFilters } from "./types";

type BoolFilter = "all" | "true" | "false";
type ProxyTypeFilter = "all" | "1" | "2" | "3";

type FilterDraft = {
  from_local: string;
  to_local: string;
  platform_name: string;
  account: string;
  target_host: string;
  egress_ip: string;
  proxy_type: ProxyTypeFilter;
  net_ok: BoolFilter;
  http_status: string;
  limit: number;
};

type DebouncedTextFilters = Pick<FilterDraft, "platform_name" | "account" | "target_host" | "egress_ip" | "http_status">;

const defaultFilters: FilterDraft = {
  from_local: "",
  to_local: "",
  platform_name: "",
  account: "",
  target_host: "",
  egress_ip: "",
  proxy_type: "all",
  net_ok: "all",
  http_status: "",
  limit: 100,
};
const FILTER_DEBOUNCE_MS = 100;
const PAGE_SIZE_OPTIONS = [20, 50, 100, 200, 500, 1000, 2000] as const;
const REQUEST_LOGS_FORWARD_BADGE_CLASS = "request-logs-proxy-badge-forward";
const REQUEST_LOGS_REVERSE_BADGE_CLASS = "request-logs-proxy-badge-reverse";
const REQUEST_LOGS_SOCKS_BADGE_CLASS = "request-logs-proxy-badge-socks";

const PAYLOAD_TABS = ["request", "response"] as const;
type PayloadTab = (typeof PAYLOAD_TABS)[number];
const EMPTY_LOGS: RequestLogItem[] = [];
const BASE64_DECODE_FAILED = "[Falha ao decodificar Base64]";
const UNSUPPORTED_CONTENT_ENCODING_PREFIX = "Content-Encoding não suportado: ";
const CONTENT_ENCODING_DECODE_FAILED_PREFIX = "Content-Encoding=";
const CONTENT_ENCODING_DECODE_FAILED_SUFFIX = " falha ao descompactar";
const RELAY_NOT_RECORDED_HINT = "A cadeia de proxies está ativada, mas a retransmissão não foi registrada nesta requisição. Isso pode ocorrer com alguns protocolos ou quando o estabelecimento da conexão falha.";

function LogNodeInfo({ log }: { log: RequestLogItem }) {
  const { t } = useI18n();
  const renderNode = (tag: string, hash = "") => tag ? (
    <Link
      className="logs-node-name"
      to={`/nodes?tag_keyword=${encodeURIComponent(tag)}`}
      title={t("Buscar {{tag}} no pool de saídas", { tag })}
      onClick={(event) => event.stopPropagation()}
    >
      {tag}
    </Link>
  ) : (
    <span className="logs-node-name" title={hash || undefined}>{hash ? hash.slice(0, 12) : "—"}</span>
  );

  return (
    <div className="logs-cell-stack">
      <div className="logs-node-path">{renderNode(log.node_tag)}</div>
      <small className="logs-node-egress">
        <span title={log.egress_ip}>{cleanIP(log.egress_ip)}</span>
        {log.chain_proxy ? (
          log.relay_node_tag || log.relay_node_hash ? (
            <span className="logs-relay-via">
              (via {renderNode(log.relay_node_tag, log.relay_node_hash)})
            </span>
          ) : (
            <span className="logs-relay-unrecorded">
              (via cadeia de proxies
              {
                    <span
                      className="logs-relay-info"
                      title={t(RELAY_NOT_RECORDED_HINT)}
                      aria-label={t(RELAY_NOT_RECORDED_HINT)}
                      role="img"
                      tabIndex={0}
                      onClick={(event) => event.stopPropagation()}
                    >
                      <Info size={12} aria-hidden="true" />
                    </span>
              })
            </span>
          )
        ) : null}
      </small>
    </div>
  );
}

function toRFC3339(localDateTime: string): string {
  if (!localDateTime) {
    return "";
  }
  const date = new Date(localDateTime);
  if (Number.isNaN(date.getTime())) {
    return "";
  }
  return date.toISOString();
}

function boolFromFilter(value: BoolFilter): boolean | undefined {
  if (value === "true") {
    return true;
  }
  if (value === "false") {
    return false;
  }
  return undefined;
}

function formatDurationMs(value: number): string {
  return `${value} ms`;
}

function formatOptionalDurationMs(value: number | undefined): string {
  if (value === undefined || value === null || value <= 0) {
    return "—";
  }
  return formatDurationMs(value);
}

function decodeBase64ToBytes(raw: string): Uint8Array | null {
  if (!raw) {
    return new Uint8Array(0);
  }

  try {
    const binary = atob(raw);
    return Uint8Array.from(binary, (char) => char.charCodeAt(0));
  } catch {
    return null;
  }
}

function decodeBytesToText(bytes: Uint8Array, charset?: string): string {
  if (!bytes.length) {
    return "";
  }

  if (charset) {
    try {
      return new TextDecoder(charset).decode(bytes);
    } catch {
      // Fallback to UTF-8 when charset is unsupported.
    }
  }

  return new TextDecoder().decode(bytes);
}

function decodeBase64ToText(raw: string): string {
  const bytes = decodeBase64ToBytes(raw);
  if (!bytes) {
    return BASE64_DECODE_FAILED;
  }
  return decodeBytesToText(bytes);
}

function parseHeaderMap(headersText: string): Map<string, string> {
  const map = new Map<string, string>();

  for (const line of headersText.split(/\r?\n/)) {
    const separatorIndex = line.indexOf(":");
    if (separatorIndex <= 0) {
      continue;
    }

    const key = line.slice(0, separatorIndex).trim().toLowerCase();
    const value = line.slice(separatorIndex + 1).trim();
    if (!key || !value) {
      continue;
    }

    const current = map.get(key);
    map.set(key, current ? `${current}, ${value}` : value);
  }

  return map;
}

function parseCharset(contentType?: string): string | undefined {
  if (!contentType) {
    return undefined;
  }
  const match = contentType.match(/charset\s*=\s*["']?([^;"'\s]+)/i);
  return match?.[1]?.trim();
}

function parseContentEncodings(contentEncoding?: string): string[] {
  if (!contentEncoding) {
    return [];
  }

  return contentEncoding
    .split(",")
    .map((token) => token.trim().toLowerCase())
    .filter((token) => token && token !== "identity");
}

function normalizeContentEncoding(token: string): "gzip" | "deflate" | "br" | "zstd" | null {
  switch (token) {
    case "gzip":
    case "x-gzip":
      return "gzip";
    case "deflate":
      return "deflate";
    case "br":
      return "br";
    case "zstd":
    case "x-zstd":
      return "zstd";
    default:
      return null;
  }
}

function translatePayloadDecodeErrorMessage(rawMessage: string, t: (text: string, options?: Record<string, unknown>) => string): string {
  if (rawMessage.startsWith(UNSUPPORTED_CONTENT_ENCODING_PREFIX)) {
    const token = rawMessage.slice(UNSUPPORTED_CONTENT_ENCODING_PREFIX.length).trim();
    return t("Content-Encoding não suportado: {{token}}", { token });
  }

  if (rawMessage.startsWith(CONTENT_ENCODING_DECODE_FAILED_PREFIX) && rawMessage.endsWith(CONTENT_ENCODING_DECODE_FAILED_SUFFIX)) {
    const token = rawMessage
      .slice(CONTENT_ENCODING_DECODE_FAILED_PREFIX.length, rawMessage.length - CONTENT_ENCODING_DECODE_FAILED_SUFFIX.length)
      .trim();
    return t("Falha ao descomprimir Content-Encoding={{token}}", { token });
  }

  return t(rawMessage);
}

async function decompressWithEncoding(bytes: Uint8Array, encoding: "gzip" | "deflate" | "br" | "zstd"): Promise<Uint8Array> {
  if (typeof DecompressionStream === "undefined") {
    throw new Error("O navegador atual não suporta DecompressionStream; a descompressão automática está indisponível.");
  }

  const stream = new Blob([new Uint8Array(bytes)]).stream().pipeThrough(new DecompressionStream(encoding as never));
  const arrayBuffer = await new Response(stream).arrayBuffer();
  return new Uint8Array(arrayBuffer);
}

async function decodeContentEncodings(bytes: Uint8Array, encodings: string[]): Promise<Uint8Array> {
  let decoded = bytes;

  // Content-Encoding is listed in the order applied, so decoding must reverse it.
  for (let i = encodings.length - 1; i >= 0; i -= 1) {
    const token = encodings[i];
    const encoding = normalizeContentEncoding(token);
    if (!encoding) {
      throw new Error(`Content-Encoding não suportado: ${token}`);
    }
    try {
      decoded = await decompressWithEncoding(decoded, encoding);
    } catch {
      throw new Error(`Content-Encoding=${token} falha ao descompactar`);
    }
  }

  return decoded;
}

async function decodePayloadBodyForDisplay(rawBodyBase64: string, headersText: string): Promise<string> {
  const bodyBytes = decodeBase64ToBytes(rawBodyBase64);
  if (!bodyBytes) {
    return BASE64_DECODE_FAILED;
  }
  if (!bodyBytes.length) {
    return "";
  }

  const headerMap = parseHeaderMap(headersText);
  const encodings = parseContentEncodings(headerMap.get("content-encoding"));
  const contentType = headerMap.get("content-type");
  let decodedBytes = bodyBytes;
  if (encodings.length) {
    try {
      decodedBytes = await decodeContentEncodings(bodyBytes, encodings);
    } catch {
      // Best-effort: fallback to undecoded bytes when content-encoding decode fails.
    }
  }

  return decodeBytesToText(decodedBytes, parseCharset(contentType));
}

function isFromBeforeTo(fromISO?: string, toISO?: string): boolean {
  if (!fromISO || !toISO) {
    return true;
  }
  return new Date(fromISO).getTime() < new Date(toISO).getTime();
}

function buildActiveFilters(draft: FilterDraft): Omit<RequestLogListFilters, "cursor"> {
  const status = Number(draft.http_status);
  const hasValidStatus = Number.isInteger(status) && status >= 100 && status <= 599;
  const from = toRFC3339(draft.from_local);
  const to = toRFC3339(draft.to_local);
  const validRange = isFromBeforeTo(from, to);

  return {
    from,
    to: validRange ? to : undefined,
    platform_name: draft.platform_name,
    account: draft.account,
    target_host: draft.target_host,
    egress_ip: draft.egress_ip,
    proxy_type: draft.proxy_type === "all" ? undefined : Number(draft.proxy_type),
    net_ok: boolFromFilter(draft.net_ok),
    http_status: hasValidStatus ? status : undefined,
    limit: draft.limit,
    fuzzy: true,
  };
}

function pickDebouncedTextFilters(filters: FilterDraft): DebouncedTextFilters {
  return {
    platform_name: filters.platform_name,
    account: filters.account,
    target_host: filters.target_host,
    egress_ip: filters.egress_ip,
    http_status: filters.http_status,
  };
}

function proxyTypeLabel(proxyType: number): string {
  if (proxyType === 1) {
    return "Proxy HTTP direto";
  }
  if (proxyType === 2) {
    return "Proxy HTTP reverso";
  }
  if (proxyType === 3) {
    return "Proxy SOCKS5 direto";
  }
  return String(proxyType);
}

function proxyTypeBadgeClassName(proxyType: number): string | null {
  if (proxyType === 1) {
    return REQUEST_LOGS_FORWARD_BADGE_CLASS;
  }
  if (proxyType === 2) {
    return REQUEST_LOGS_REVERSE_BADGE_CLASS;
  }
  if (proxyType === 3) {
    return REQUEST_LOGS_SOCKS_BADGE_CLASS;
  }
  return null;
}

function dateLocale(): string {
  return getCurrentLocale();
}


function splitDateTime(input: string): { date: string; time: string } {
  if (!input) {
    return { date: "—", time: "—" };
  }

  const value = new Date(input);
  if (Number.isNaN(value.getTime())) {
    return { date: input, time: "—" };
  }

  const date = new Intl.DateTimeFormat(dateLocale(), {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).format(value);

  const time = new Intl.DateTimeFormat(dateLocale(), {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
  }).format(value);

  return { date, time };
}

export function RequestLogsPage() {
  const { t } = useI18n();
  const [filters, setFilters] = useState<FilterDraft>(() => ({
    ...defaultFilters,
    limit: readPageSize("request-logs", PAGE_SIZE_OPTIONS, defaultFilters.limit),
  }));
  const [debouncedTextFilters, setDebouncedTextFilters] = useState<DebouncedTextFilters>(() =>
    pickDebouncedTextFilters(defaultFilters),
  );
  const [cursorStack, setCursorStack] = useState<string[]>([""]);
  const [pageIndex, setPageIndex] = useState(0);
  const [selectedLogId, setSelectedLogId] = useState("");
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [payloadTab, setPayloadTab] = useState<PayloadTab>("request");
  const [payloadData, setPayloadData] = useState<{ headers: string; body: string }>({
    headers: "",
    body: "",
  });
  const [payloadDecodePending, setPayloadDecodePending] = useState(false);
  const { toasts, dismissToast } = useToast();

  const configQuery = useQuery({
    queryKey: ["system-config"],
    queryFn: getSystemConfig,
    staleTime: 60_000,
  });

  useEffect(() => {
    const timeoutID = window.setTimeout(() => {
      setDebouncedTextFilters({
        platform_name: filters.platform_name,
        account: filters.account,
        target_host: filters.target_host,
        egress_ip: filters.egress_ip,
        http_status: filters.http_status,
      });
    }, FILTER_DEBOUNCE_MS);
    return () => window.clearTimeout(timeoutID);
  }, [filters.account, filters.egress_ip, filters.http_status, filters.platform_name, filters.target_host]);

  const queryFilters = useMemo<FilterDraft>(
    () => ({
      from_local: filters.from_local,
      to_local: filters.to_local,
      proxy_type: filters.proxy_type,
      net_ok: filters.net_ok,
      limit: filters.limit,
      ...debouncedTextFilters,
    }),
    [
      debouncedTextFilters,
      filters.from_local,
      filters.limit,
      filters.net_ok,
      filters.proxy_type,
      filters.to_local,
    ],
  );
  const activeFilters = useMemo(() => buildActiveFilters(queryFilters), [queryFilters]);
  const cursor = cursorStack[pageIndex] || "";

  const rangeInvalid = useMemo(() => {
    const from = toRFC3339(filters.from_local);
    const to = toRFC3339(filters.to_local);
    return Boolean(from && to && !isFromBeforeTo(from, to));
  }, [filters.from_local, filters.to_local]);

  const httpStatusInvalid = useMemo(() => {
    const raw = filters.http_status.trim();
    if (!raw) {
      return false;
    }
    const value = Number(raw);
    return !(Number.isInteger(value) && value >= 100 && value <= 599);
  }, [filters.http_status]);

  const logsQuery = useQuery({
    queryKey: ["request-logs", activeFilters, cursor],
    queryFn: () => listRequestLogs({ ...activeFilters, cursor }),
    refetchInterval: pageIndex === 0 ? 15_000 : false,
    placeholderData: (prev) => prev,
  });

  const logs = logsQuery.data?.items ?? EMPTY_LOGS;
  const isPageTransitioning = logsQuery.isFetching && logsQuery.isPlaceholderData;

  const visibleLogs = isPageTransitioning ? EMPTY_LOGS : logs;

  const selectedLog = useMemo(() => {
    if (!selectedLogId) {
      return null;
    }
    return logs.find((item) => item.id === selectedLogId) ?? null;
  }, [logs, selectedLogId]);

  const detailLogId = selectedLogId;
  const drawerVisible = drawerOpen && Boolean(detailLogId);

  const detailQuery = useQuery({
    queryKey: ["request-log", detailLogId],
    queryFn: () => getRequestLog(detailLogId),
    enabled: drawerVisible,
  });

  const detailLog: RequestLogItem | null = detailQuery.data ?? selectedLog ?? null;

  const payloadQuery = useQuery({
    queryKey: ["request-log-payload", detailLogId],
    queryFn: () => getRequestLogPayloads(detailLogId),
    enabled: drawerVisible && Boolean(detailLog?.payload_present),
    staleTime: 30_000,
  });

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

  const updateFilter = <K extends keyof FilterDraft>(key: K, value: FilterDraft[K]) => {
    setFilters((prev) => ({ ...prev, [key]: value }));
    setCursorStack([""]);
    setPageIndex(0);
    setSelectedLogId("");
    setDrawerOpen(false);
  };

  const resetFilters = () => {
    setFilters((previous) => ({ ...defaultFilters, limit: previous.limit }));
    setDebouncedTextFilters(pickDebouncedTextFilters(defaultFilters));
    setCursorStack([""]);
    setPageIndex(0);
    setSelectedLogId("");
    setDrawerOpen(false);
  };

  const openDrawer = (logId: string) => {
    setSelectedLogId(logId);
    setDrawerOpen(true);
    setPayloadTab("request");
  };

  const moveNext = () => {
    if (isPageTransitioning) {
      return;
    }

    const nextCursor = logsQuery.data?.next_cursor;
    if (!nextCursor) {
      return;
    }

    setCursorStack((prev) => {
      const expectedNextIndex = pageIndex + 1;
      if (prev[expectedNextIndex] === nextCursor) {
        return prev;
      }
      return [...prev.slice(0, expectedNextIndex), nextCursor];
    });
    setPageIndex((prev) => prev + 1);
    setSelectedLogId("");
    setDrawerOpen(false);
  };

  const movePrev = () => {
    if (isPageTransitioning) {
      return;
    }

    setPageIndex((prev) => Math.max(0, prev - 1));
    setSelectedLogId("");
    setDrawerOpen(false);
  };

  useEffect(() => {
    let cancelled = false;
    const payload = payloadQuery.data;

    if (!payload) {
      setPayloadData({ headers: "", body: "" });
      setPayloadDecodePending(false);
      return () => {
        cancelled = true;
      };
    }

    setPayloadData({ headers: "", body: "" });
    setPayloadDecodePending(true);

    const decodePayload = async () => {
      const [headersBase64, bodyBase64] =
        payloadTab === "request"
          ? [payload.req_headers_b64, payload.req_body_b64]
          : [payload.resp_headers_b64, payload.resp_body_b64];

      const rawHeaders = decodeBase64ToText(headersBase64).trimEnd();
      const rawBody = (await decodePayloadBodyForDisplay(bodyBase64, rawHeaders)).trimEnd();
      const headers = rawHeaders === BASE64_DECODE_FAILED ? t(rawHeaders) : rawHeaders;
      const body = rawBody === BASE64_DECODE_FAILED ? t(rawBody) : rawBody;

      if (cancelled) {
        return;
      }
      setPayloadData({ headers, body });
      setPayloadDecodePending(false);
    };

    void decodePayload().catch((error: unknown) => {
      if (cancelled) {
        return;
      }
      const message = error instanceof Error ? translatePayloadDecodeErrorMessage(error.message, t) : t("Erro desconhecido");
      setPayloadData({ headers: "", body: t("[Falha ao decodificar o corpo: {{message}}]", { message }) });
      setPayloadDecodePending(false);
    });

    return () => {
      cancelled = true;
    };
  }, [payloadQuery.data, payloadTab, t]);

  const hasMore = Boolean(logsQuery.data?.has_more && logsQuery.data?.next_cursor);
  const renderProxyTypeBadge = (proxyType: number, context: "table" | "drawer" = "table") => {
    const className = proxyTypeBadgeClassName(proxyType);
    if (!className) {
      return t(proxyTypeLabel(proxyType));
    }

    let label = "";
    if (proxyType === 1) {
      label = context === "drawer" ? t("HTTP") : t("Direto");
    } else if (proxyType === 2) {
      label = t("Reverso");
    } else {
      label = t("SOCKS5");
    }

    return <Badge className={className}>{label}</Badge>;
  };

  const col = useMemo(() => createColumnHelper<RequestLogItem>(), []);

  const logColumns = useMemo(
    () => [
      col.accessor("ts", {
        header: t("Horário"),
        cell: (info) => {
          const timeParts = splitDateTime(info.getValue());
          return (
            <div className="logs-cell-stack logs-time-cell">
              <span>{timeParts.time}</span>
              <small>{timeParts.date}</small>
            </div>
          );
        },
      }),
      col.accessor("proxy_type", {
        header: t("Proxy"),
        cell: (info) => renderProxyTypeBadge(info.getValue()),
      }),
      col.display({
        id: "platform_account",
        header: t("Plataforma / Conta"),
        cell: (info) => {
          const log = info.row.original;
          return (
            <div className="logs-cell-stack">
              <span>{log.platform_name || "—"}</span>
              <small>{log.account || "—"}</small>
            </div>
          );
        },
      }),
      col.display({
        id: "target",
        header: t("Destino"),
        cell: (info) => {
          const log = info.row.original;
          return (
            <div className="logs-cell-stack">
              <span title={log.target_host}>{log.target_host || "—"}</span>
              <small title={log.target_url}>{log.target_url || "—"}</small>
            </div>
          );
        },
      }),
      col.display({
        id: "http",
        header: t("HTTP"),
        cell: (info) => {
          const log = info.row.original;
          return (
            <div className="logs-cell-stack">
              <span>{log.http_method || "—"}</span>
              <small>{log.http_status || "—"}</small>
            </div>
          );
        },
      }),

      col.accessor("net_ok", {
        header: t("Rede"),
        cell: (info) => (
          <Badge variant={info.getValue() ? "success" : "warning"}>
            {info.getValue() ? t("Sucesso") : t("Falhou")}
          </Badge>
        ),
      }),
      col.accessor("first_byte_duration_ms", {
        header: t("TTFB"),
        cell: (info) => formatOptionalDurationMs(info.getValue()),
      }),
      col.accessor("duration_ms", {
        header: t("Latência total"),
        cell: (info) => formatDurationMs(info.getValue()),
      }),
      col.display({
        id: "traffic",
        header: t("Tráfego"),
        cell: (info) => {
          const log = info.row.original;
          return formatBytes((log.ingress_bytes || 0) + (log.egress_bytes || 0));
        },
      }),
      col.display({
        id: "node",
        header: t("Saída"),
        cell: (info) => {
          const log = info.row.original;
          return (
            <LogNodeInfo log={log} />
          );
        },
      }),
    ],
    [col, t]
  );

  return (
    <section className="nodes-page">
      <header className="module-header">
        <div>
          <h2>{t("Logs de requisição")}</h2>
          <p className="module-description">{t("Filtre os registros de requisição por condições para localizar problemas rapidamente.")}</p>
        </div>
        {!configQuery.isLoading && configQuery.data && (
          <Link to="/system-config" style={{ display: "flex", textDecoration: "none" }}>
            <Badge variant={configQuery.data.request_log_enabled ? "success" : "warning"} style={{ cursor: "pointer", fontSize: "13px", padding: "6px 12px" }}>
              {configQuery.data.request_log_enabled ? t("O registro de requisições em tempo real está ativado") : t("O registro de requisições em tempo real está desativado")}
            </Badge>
          </Link>
        )}
      </header>

      <ToastContainer toasts={toasts} onDismiss={dismissToast} />

      <Card className="filter-card platform-list-card platform-directory-card">
        <div className="list-card-header">
          <div style={{ display: "flex", flexDirection: "column", gap: "0.75rem", width: "100%" }}>
            {/* 时间与路由信息 */}
            <div
              className="logs-inline-filters"
              style={{ display: "flex", flexWrap: "wrap", gap: "0.75rem", alignItems: "flex-end" }}
            >
              <div style={{ flex: 1, display: "flex", flexDirection: "column", gap: "0.25rem" }}>
                <label htmlFor="logs-from" style={{ fontSize: "0.75rem", color: "var(--text-secondary)" }}>
                  {t("Horário de início")}
                </label>
                <Input
                  id="logs-from"
                  type="datetime-local"
                  value={filters.from_local}
                  onChange={(event) => updateFilter("from_local", event.target.value)}
                  style={{ width: "100%", padding: "4px 8px", fontSize: "0.875rem", minHeight: "32px", height: "32px" }}
                />
              </div>

              <div style={{ flex: 1, display: "flex", flexDirection: "column", gap: "0.25rem" }}>
                <label htmlFor="logs-to" style={{ fontSize: "0.75rem", color: "var(--text-secondary)" }}>
                  {t("Horário de término")}
                </label>
                <Input
                  id="logs-to"
                  type="datetime-local"
                  value={filters.to_local}
                  onChange={(event) => updateFilter("to_local", event.target.value)}
                  style={{ width: "100%", padding: "4px 8px", fontSize: "0.875rem", minHeight: "32px", height: "32px" }}
                />
              </div>

              <div style={{ flex: 1, display: "flex", flexDirection: "column", gap: "0.25rem" }}>
                <label htmlFor="logs-platform-name" style={{ fontSize: "0.75rem", color: "var(--text-secondary)" }}>
                  {t("Plataforma")}
                </label>
                <Input
                  id="logs-platform-name"
                  value={filters.platform_name}
                  onChange={(event) => updateFilter("platform_name", event.target.value)}
                  style={{ width: "100%", padding: "4px 8px", fontSize: "0.875rem", minHeight: "32px", height: "32px" }}
                />
              </div>

              <div style={{ flex: 1, display: "flex", flexDirection: "column", gap: "0.25rem" }}>
                <label htmlFor="logs-account" style={{ fontSize: "0.75rem", color: "var(--text-secondary)" }}>
                  {t("Conta")}
                </label>
                <Input
                  id="logs-account"
                  value={filters.account}
                  onChange={(event) => updateFilter("account", event.target.value)}
                  style={{ width: "100%", padding: "4px 8px", fontSize: "0.875rem", minHeight: "32px", height: "32px" }}
                />
              </div>

              <div style={{ flex: 1, display: "flex", flexDirection: "column", gap: "0.25rem" }}>
                <label htmlFor="logs-target-host" style={{ fontSize: "0.75rem", color: "var(--text-secondary)" }}>
                  {t("Host de destino")}
                </label>
                <Input
                  id="logs-target-host"
                  value={filters.target_host}
                  onChange={(event) => updateFilter("target_host", event.target.value)}
                  style={{ width: "100%", padding: "4px 8px", fontSize: "0.875rem", minHeight: "32px", height: "32px" }}
                />
              </div>
            </div>

            {/* 网络状态与操作 */}
            <div
              className="logs-inline-filters"
              style={{ display: "flex", flexWrap: "wrap", gap: "0.75rem", alignItems: "flex-end" }}
            >
              <div style={{ flex: 1, display: "flex", flexDirection: "column", gap: "0.25rem" }}>
                <label htmlFor="logs-proxy-type" style={{ fontSize: "0.75rem", color: "var(--text-secondary)" }}>
                  {t("Tipo de proxy")}
                </label>
                <Select
                  id="logs-proxy-type"
                  value={filters.proxy_type}
                  onChange={(event) => updateFilter("proxy_type", event.target.value as ProxyTypeFilter)}
                  style={{ width: "100%", padding: "4px 8px", fontSize: "0.875rem", minHeight: "32px", height: "32px" }}
                >
                  <option value="all">{t("Todos")}</option>
                  <option value="1">{t("Proxy HTTP direto")}</option>
                  <option value="2">{t("Proxy HTTP reverso")}</option>
                  <option value="3">{t("Proxy SOCKS5 direto")}</option>
                </Select>
              </div>

              <div style={{ flex: 1, display: "flex", flexDirection: "column", gap: "0.25rem" }}>
                <label htmlFor="logs-egress-ip" style={{ fontSize: "0.75rem", color: "var(--text-secondary)" }}>
                  {t("IP de saída")}
                </label>
                <Input
                  id="logs-egress-ip"
                  value={filters.egress_ip}
                  onChange={(event) => updateFilter("egress_ip", event.target.value)}
                  style={{ width: "100%", padding: "4px 8px", fontSize: "0.875rem", minHeight: "32px", height: "32px" }}
                />
              </div>

              <div style={{ flex: 1, display: "flex", flexDirection: "column", gap: "0.25rem" }}>
                <label htmlFor="logs-net-ok" style={{ fontSize: "0.75rem", color: "var(--text-secondary)" }}>
                  {t("Status da rede")}
                </label>
                <Select
                  id="logs-net-ok"
                  value={filters.net_ok}
                  onChange={(event) => updateFilter("net_ok", event.target.value as BoolFilter)}
                  style={{ width: "100%", padding: "4px 8px", fontSize: "0.875rem", minHeight: "32px", height: "32px" }}
                >
                  <option value="all">{t("Todos")}</option>
                  <option value="true">{t("Sucesso")}</option>
                  <option value="false">{t("Falhou")}</option>
                </Select>
              </div>

              <div style={{ flex: 1, display: "flex", flexDirection: "column", gap: "0.25rem" }}>
                <label htmlFor="logs-http-status" style={{ fontSize: "0.75rem", color: "var(--text-secondary)" }}>
                  {t("Status HTTP")}
                </label>
                <Input
                  id="logs-http-status"
                  placeholder="100-599"
                  value={filters.http_status}
                  onChange={(event) => updateFilter("http_status", event.target.value)}
                  style={{ width: "100%", padding: "4px 8px", fontSize: "0.875rem", minHeight: "32px", height: "32px" }}
                />
              </div>

              <div style={{ flex: "0 0 auto", display: "flex", gap: "0.5rem", marginBottom: "0.125rem", marginLeft: "auto" }}>
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() => void logsQuery.refetch()}
                  disabled={logsQuery.isFetching}
                  style={{ minHeight: "32px", height: "32px", padding: "0 0.75rem", display: "flex", alignItems: "center", gap: "0.25rem" }}
                >
                  <RefreshCw size={14} className={logsQuery.isFetching ? "spin" : undefined} />
                  {t("Atualizar")}
                </Button>
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={resetFilters}
                  style={{ minHeight: "32px", height: "32px", padding: "0 0.75rem", display: "flex", alignItems: "center", gap: "0.25rem" }}
                >
                  <Eraser size={14} />
                  {t("Redefinir")}
                </Button>
              </div>
            </div>
          </div>
        </div>

        {rangeInvalid ? <div className="callout callout-warning">{t("Intervalo inválido: o horário inicial deve ser anterior ao final; o filtro de horário final está temporariamente ignorado.")}</div> : null}
        {httpStatusInvalid ? <div className="callout callout-warning">{t("O status HTTP deve ser um inteiro entre 100 e 599; a entrada atual está sendo ignorada.")}</div> : null}
      </Card>

      <Card className="nodes-table-card platform-cards-container subscriptions-table-card">
        {logsQuery.isLoading || isPageTransitioning ? <p className="muted">{t("Carregando logs...")}</p> : null}

        {logsQuery.isError ? (
          <div className="callout callout-error">
            <AlertTriangle size={14} />
            <span>{formatApiErrorMessage(logsQuery.error, t)}</span>
          </div>
        ) : null}

        {!logsQuery.isLoading && !isPageTransitioning && !visibleLogs.length ? (
          <div className="empty-box">
            <Sparkles size={16} />
            <p>{t("Nenhum log corresponde")}</p>
          </div>
        ) : null}

        {visibleLogs.length ? (
          <DataTable
            data={visibleLogs}
            columns={logColumns}
            onRowClick={(log) => openDrawer(log.id)}
            selectedRowId={drawerVisible ? detailLogId : undefined}
            getRowId={(log) => log.id}
            className="data-table-logs"
            wrapClassName="data-table-wrap-logs"
          />
        ) : null}

        <CursorPagination
          pageIndex={pageIndex}
          hasMore={hasMore}
          pageSize={filters.limit}
          pageSizeOptions={PAGE_SIZE_OPTIONS}
          disabled={isPageTransitioning}
          onPageSizeChange={(limit) => {
            savePageSize("request-logs", limit);
            updateFilter("limit", limit);
          }}
          onPrev={movePrev}
          onNext={moveNext}
        />
      </Card>

      {drawerVisible && detailLog ? (
        <div
          className="drawer-overlay"
          role="dialog"
          aria-modal="true"
          aria-label={t("Detalhes do log de requisição {{id}}", { id: detailLog.id })}
          onClick={() => setDrawerOpen(false)}
        >
          <Card className="drawer-panel" onClick={(event) => event.stopPropagation()}>
            <div className="drawer-header">
              <div>
                <h3>{detailLog.target_host || detailLog.account || t("Detalhes do log de requisição")}</h3>
                <p>{detailLog.id}</p>
              </div>
              <div className="drawer-header-actions">
                <Button variant="ghost" size="sm" aria-label={t("Fechar painel de detalhes")} onClick={() => setDrawerOpen(false)}>
                  <X size={16} />
                </Button>
              </div>
            </div>

            <div className="platform-drawer-layout">
              <section className="platform-drawer-section">
                <div className="platform-drawer-section-head">
                  <h4>{t("Resumo do log")}</h4>
                  <p>{t("Horário da requisição, resultado do protocolo e informações de roteamento da plataforma.")}</p>
                </div>

                {detailQuery.isError ? (
                  <div className="callout callout-error">
                    <AlertTriangle size={14} />
                    <span>{formatApiErrorMessage(detailQuery.error, t)}</span>
                  </div>
                ) : null}

                <div className="stats-grid">
                  <div>
                    <span>{t("Horário")}</span>
                    <p>{formatDateTime(detailLog.ts)}</p>
                  </div>
                  <div>
                    <span>{t("Tipo de proxy")}</span>
                    <p>{renderProxyTypeBadge(detailLog.proxy_type, "drawer")}</p>
                  </div>
                  <div>
                    <span>{t("HTTP")}</span>
                    <p>
                      {detailLog.http_method || "—"} {detailLog.http_status || "—"}
                    </p>
                  </div>

                  <div>
                    <span>{t("TTFB")}</span>
                    <p>{formatOptionalDurationMs(detailLog.first_byte_duration_ms)}</p>
                  </div>
                  <div>
                    <span>{t("Latência total")}</span>
                    <p>{formatDurationMs(detailLog.duration_ms)}</p>
                  </div>
                  <div>
                    <span>{t("Plataforma")}</span>
                    <p>{detailLog.platform_name || "—"}</p>
                  </div>
                  <div>
                    <span>{t("Conta")}</span>
                    <p>{detailLog.account || "—"}</p>
                  </div>
                  <div>
                    <span>{t("IP de saída")}</span>
                    <p>{cleanIP(detailLog.egress_ip)}</p>
                  </div>
                  <div>
                    <span>{t("IP do cliente")}</span>
                    <p>{detailLog.client_ip || "—"}</p>
                  </div>
                </div>
              </section>

              <section className="platform-drawer-section">
                <div className="platform-drawer-section-head">
                  <h4>{t("Diagnóstico")}</h4>
                  <p>{t("Diagnóstico de anomalias e análise do estado das conexões.")}</p>
                </div>
                <div style={{
                  backgroundColor: "var(--surface)",
                  border: "1px solid var(--border)",
                  borderRadius: "12px",
                  padding: "16px",
                  fontFamily: "ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace",
                  fontSize: "13px",
                  color: "var(--text-secondary)",
                  lineHeight: "1.6",
                }}>
                  {(detailLog.resin_error || detailLog.upstream_stage || detailLog.upstream_err_kind || detailLog.upstream_errno || detailLog.upstream_err_msg) ? (
                    <table style={{ borderCollapse: "collapse", width: "100%" }}>
                      <tbody>
                        {detailLog.resin_error ? (
                          <tr>
                            <td style={{ color: "var(--danger)", fontWeight: 600, paddingBottom: "8px", paddingRight: "16px", whiteSpace: "nowrap", verticalAlign: "top", width: "1%" }}>{t("Erro do Resin:")}</td>
                            <td style={{ color: "var(--text)", paddingBottom: "8px", wordBreak: "break-all", verticalAlign: "top" }}>{detailLog.resin_error}</td>
                          </tr>
                        ) : null}
                        {detailLog.upstream_stage ? (
                          <tr>
                            <td style={{ color: "var(--warning)", fontWeight: 600, paddingBottom: "8px", paddingRight: "16px", whiteSpace: "nowrap", verticalAlign: "top", width: "1%" }}>{t("Etapa com falha:")}</td>
                            <td style={{ color: "var(--text)", paddingBottom: "8px", wordBreak: "break-all", verticalAlign: "top" }}>{detailLog.upstream_stage}</td>
                          </tr>
                        ) : null}
                        {detailLog.upstream_err_kind ? (
                          <tr>
                            <td style={{ fontWeight: 600, paddingBottom: "8px", paddingRight: "16px", whiteSpace: "nowrap", verticalAlign: "top", width: "1%" }}>{t("Tipo de erro:")}</td>
                            <td style={{ color: "var(--text)", paddingBottom: "8px", wordBreak: "break-all", verticalAlign: "top" }}>{detailLog.upstream_err_kind}</td>
                          </tr>
                        ) : null}
                        {detailLog.upstream_errno ? (
                          <tr>
                            <td style={{ fontWeight: 600, paddingBottom: "8px", paddingRight: "16px", whiteSpace: "nowrap", verticalAlign: "top", width: "1%" }}>Errno:</td>
                            <td style={{ color: "var(--text)", paddingBottom: "8px", wordBreak: "break-all", verticalAlign: "top" }}>{detailLog.upstream_errno}</td>
                          </tr>
                        ) : null}
                        {detailLog.upstream_err_msg ? (
                          <tr>
                            <td style={{ fontWeight: 600, paddingBottom: "8px", paddingRight: "16px", whiteSpace: "nowrap", verticalAlign: "top", width: "1%" }}>{t("Detalhes do erro:")}</td>
                            <td style={{ color: "var(--text)", paddingBottom: "8px", wordBreak: "break-all", verticalAlign: "top" }}>{detailLog.upstream_err_msg}</td>
                          </tr>
                        ) : null}
                      </tbody>
                    </table>
                  ) : null}
                  {!detailLog.resin_error && !detailLog.upstream_stage && !detailLog.upstream_err_kind && !detailLog.upstream_err_msg ? (
                    <div style={{ color: "var(--success)", display: "flex", alignItems: "center", gap: "6px" }}>
                      <span style={{ display: "inline-block", width: "8px", height: "8px", borderRadius: "50%", backgroundColor: "var(--success)" }}></span>
                      {t("Nenhuma informação de diagnóstico foi gerada para esta requisição")}
                    </div>
                  ) : null}
                </div>
              </section>

              <section className="platform-drawer-section">
                <div className="platform-drawer-section-head">
                  <h4>{t("Destino e saída")}</h4>
                  <p>{t("Destino da requisição e informações da saída correspondente.")}</p>
                </div>

                <div className="stats-grid">
                  <div>
                    <span>{t("Endereço de destino")}</span>
                    <p>{detailLog.target_host || "—"}</p>
                    <code style={{ display: 'block', marginTop: '4px', fontSize: '11px', color: 'var(--text-muted)', wordBreak: 'break-all' }}>{detailLog.target_url || "—"}</code>
                  </div>

                  <div>
                    <span>{t("Tráfego")}</span>
                    <p>{formatBytes((detailLog.ingress_bytes || 0) + (detailLog.egress_bytes || 0))}</p>
                    <div style={{ display: 'flex', gap: '8px', marginTop: '4px', fontSize: '11px', color: 'var(--text-muted)' }}>
                      <span>↓ {formatBytes(detailLog.ingress_bytes || 0)}</span>
                      <span>↑ {formatBytes(detailLog.egress_bytes || 0)}</span>
                    </div>
                  </div>

                  <div>
                    <span>{t("Saída")}</span>
                    <LogNodeInfo log={detailLog} />
                    <code style={{ display: 'block', marginTop: '4px', fontSize: '11px', color: 'var(--text-muted)', wordBreak: 'break-all' }}>{detailLog.node_hash || "—"}</code>
                    {detailLog.chain_proxy && detailLog.relay_node_hash ? (
                      <code className="muted" style={{ fontSize: "11px", wordBreak: "break-all" }}>
                        {t("Retransmissão")}: {detailLog.relay_node_hash}
                      </code>
                    ) : null}
                  </div>
                </div>
              </section>

              <section className="platform-drawer-section">
                <div className="platform-drawer-section-head">
                  <h4>{t("Conteúdo")}</h4>
                  <p>{t("Veja o conteúdo de requisição/resposta.")}</p>
                </div>

                {!detailLog.payload_present ? (
                  <p className="muted" style={{ fontSize: "13px" }}>{t("Este log não registrou conteúdo.")}</p>
                ) : (
                  <section className="logs-payload-section">
                    <div className="segmented-control logs-payload-tabs">
                      {PAYLOAD_TABS.map((tab) => {
                        const labelMap: Record<PayloadTab, string> = {
                          request: t("Requisição"),
                          response: t("Resposta"),
                        };

                        const truncated = payloadQuery.data
                          ? (tab === "request"
                            ? payloadQuery.data.truncated.req_headers || payloadQuery.data.truncated.req_body
                            : payloadQuery.data.truncated.resp_headers || payloadQuery.data.truncated.resp_body)
                          : false;

                        return (
                          <button
                            key={tab}
                            type="button"
                            className="segmented-control-option payload-tab"
                            aria-pressed={payloadTab === tab}
                            onClick={() => setPayloadTab(tab)}
                          >
                            <span>{labelMap[tab]}</span>
                            {truncated ? <Badge variant="warning">{t("Truncado")}</Badge> : null}
                          </button>
                        );
                      })}
                    </div>

                    {payloadQuery.isError ? (
                      <div className="callout callout-error">
                        <AlertTriangle size={14} />
                        <span>{formatApiErrorMessage(payloadQuery.error, t)}</span>
                      </div>
                    ) : null}

                    {(payloadQuery.isFetching || payloadDecodePending) && !(payloadData.headers || payloadData.body) ? (
                      <div className="callout" style={{ marginTop: "12px", color: "var(--text-secondary)" }}>
                        <RefreshCw size={14} className="spin" />
                        <span>{t("Carregando conteúdo...")}</span>
                      </div>
                    ) : (
                      <>
                        <pre className="logs-payload-box" style={{ minHeight: "auto", border: "1px solid var(--border)", marginBottom: "8px" }}>
                          {payloadData.headers || t("(cabeçalhos vazios)")}
                        </pre>
                        <pre className="logs-payload-box">
                          {payloadData.body || t("(corpo vazio)")}
                        </pre>
                      </>
                    )}
                  </section>
                )}
              </section>
            </div>
          </Card>
        </div>
      ) : null}
    </section>
  );
}
