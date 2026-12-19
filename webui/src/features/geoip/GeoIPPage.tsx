import { useMutation, useQuery } from "@tanstack/react-query";
import { AlertTriangle, ArrowDownToLine, Database, RefreshCw, Search, Sparkles } from "lucide-react";
import { useMemo, useState } from "react";
import { Badge } from "../../components/ui/Badge";
import { Button } from "../../components/ui/Button";
import { Card } from "../../components/ui/Card";
import { Input } from "../../components/ui/Input";
import { ToastContainer } from "../../components/ui/Toast";
import { useToast } from "../../hooks/useToast";
import { useI18n } from "../../i18n";
import { formatApiErrorMessage } from "../../lib/error-message";
import { formatDateTime } from "../../lib/time";
import { getRegionName } from "../nodes/regions";
import { getGeoIPStatus, lookupIP, updateGeoIPNow } from "./api";
import type { GeoIPLookupResult } from "./types";

function getFlagEmoji(countryCode: string) {
  if (!countryCode || countryCode.length !== 2) return "";
  const codePoints = countryCode
    .toUpperCase()
    .split("")
    .map((char) => 127397 + char.charCodeAt(0));
  return String.fromCodePoint(...codePoints);
}

function statusVariant(hasValue: boolean): "success" | "warning" {
  return hasValue ? "success" : "warning";
}

export function GeoIPPage() {
  const { t } = useI18n();
  const [singleIP, setSingleIP] = useState("");
  const [singleResult, setSingleResult] = useState<GeoIPLookupResult | null>(null);
  const { toasts, showToast, dismissToast } = useToast();

  const statusQuery = useQuery({
    queryKey: ["geoip-status"],
    queryFn: getGeoIPStatus,
    refetchInterval: 60_000,
  });

  const lookupMutation = useMutation({
    mutationFn: async () => {
      const ip = singleIP.trim();
      if (!ip) {
        throw new Error(t("Informe um endereço IP"));
      }
      return lookupIP(ip);
    },
    onSuccess: (result) => {
      setSingleResult(result);
    },
    onError: (error) => {
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const updateMutation = useMutation({
    mutationFn: updateGeoIPNow,
    onSuccess: async () => {
      await statusQuery.refetch();
      showToast("success", t("Atualização do banco GeoIP disparada"));
    },
    onError: (error) => {
      showToast("error", formatApiErrorMessage(error, t));
    },
  });

  const status = statusQuery.data;
  const hasDBTime = Boolean(status?.db_mtime);
  const hasNextSchedule = Boolean(status?.next_scheduled_update);

  const singleRegion = useMemo(() => {
    if (!singleResult || !singleResult.region) {
      return t("(vazio)");
    }
    const code = singleResult.region.toUpperCase();
    const name = getRegionName(code);
    if (!name) {
      return code;
    }
    const emoji = getFlagEmoji(code);
    return `${emoji} ${code} ${name}`;
  }, [singleResult, t]);

  return (
    <section className="geoip-page">
      <header className="module-header">
        <div>
          <h2>{t("Recursos")}</h2>
          <p className="module-description">{t("Consulte a região de IPs e mantenha o banco GeoIP.")}</p>
        </div>
      </header>

      <ToastContainer toasts={toasts} onDismiss={dismissToast} />

      <Card className="platform-cards-container platform-directory-card" style={{ display: "flex", flexDirection: "column", gap: "1rem" }}>
        <div className="list-card-header">
          <div>
            <h3>GeoIP</h3>
            <p>{t("Veja o status do banco de dados e faça consultas de IP.")}</p>
          </div>
          <Button variant="secondary" size="sm" onClick={() => void statusQuery.refetch()} disabled={statusQuery.isFetching}>
            <RefreshCw size={16} className={statusQuery.isFetching ? "spin" : undefined} />
            {t("Atualizar")}
          </Button>
        </div>

        <div className="geoip-layout">
          <Card className="geoip-status-card">
            <div className="detail-header">
              <div>
                <h3>{t("Status do banco de dados")}</h3>
                <p>{t("Horário de carregamento atual e próxima atualização agendada")}</p>
              </div>
              <Database size={16} />
            </div>

            {statusQuery.isError ? (
              <div className="callout callout-error">
                <AlertTriangle size={14} />
                <span>{formatApiErrorMessage(statusQuery.error, t)}</span>
              </div>
            ) : null}

            <div className="geoip-status-grid">
              <div className="geoip-kv">
                <span>{t("Banco de dados atualizado em")}</span>
                <p>{hasDBTime ? formatDateTime(status?.db_mtime || "") : "-"}</p>
              </div>
              <div className="geoip-kv">
                <span>{t("Próxima atualização agendada")}</span>
                <p>{hasNextSchedule ? formatDateTime(status?.next_scheduled_update || "") : "-"}</p>
              </div>
            </div>

            <div className="geoip-actions">
              <Badge variant={statusVariant(hasDBTime)}>
                {hasDBTime ? t("Banco de dados carregado") : t("Banco de dados não carregado")}
              </Badge>
              <Button size="sm" variant="secondary" onClick={() => void updateMutation.mutateAsync()} disabled={updateMutation.isPending}>
                <ArrowDownToLine size={14} className={updateMutation.isPending ? "spin" : undefined} />
                {updateMutation.isPending ? t("Atualizando...") : t("Atualizar agora")}
              </Button>
            </div>
          </Card>

          <Card className="geoip-single-card">
            <div className="detail-header">
              <div>
                <h3>{t("Consulta de IP único")}</h3>
                <p>{t("Informe um IP e clique em consultar.")}</p>
              </div>
            </div>

            <div className="form-grid single-column" style={{ marginTop: "16px", marginBottom: "16px" }}>
              <div className="field-group">
                <div style={{ display: "flex", gap: "8px" }}>
                  <Input
                    id="geoip-single-ip"
                    placeholder={t("Informe um endereço IP, por exemplo 8.8.8.8")}
                    value={singleIP}
                    onChange={(event) => setSingleIP(event.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter") {
                        e.preventDefault();
                        void lookupMutation.mutateAsync();
                      }
                    }}
                  />
                  <Button
                    variant="secondary"
                    onClick={() => void lookupMutation.mutateAsync()}
                    disabled={lookupMutation.isPending}
                    style={{ padding: "0 12px" }}
                    title={t("Consultar")}
                  >
                    <Search size={16} className={lookupMutation.isPending ? "spin" : undefined} />
                  </Button>
                </div>
              </div>
            </div>

            {singleResult ? (
              <div className="geoip-result">
                <div>
                  <span>IP</span>
                  <p>{singleResult.ip}</p>
                </div>
                <div>
                  <span>{t("Região")}</span>
                  <p>{singleRegion}</p>
                </div>
              </div>
            ) : (
              <div className="empty-box">
                <Sparkles size={16} />
                <p>{t("Informe um IP para consultar")}</p>
              </div>
            )}
          </Card>
        </div>
      </Card>
    </section>
  );
}
