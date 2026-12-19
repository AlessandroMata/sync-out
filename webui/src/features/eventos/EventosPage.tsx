import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Card } from "../../components/ui/Card";
import { Select } from "../../components/ui/Select";
import { useI18n } from "../../i18n";
import { NomeTribunal } from "../tribunais/nome";
import { listEventos } from "./api";

const TIPOS = ["rotacao_iniciada", "rotacao_concluida", "rotacao_falhou", "tribunal_parado", "ip_duplicado"];

export function EventosPage() {
  const { t } = useI18n();
  const [tipo, setTipo] = useState("");
  const query = useQuery({ queryKey: ["eventos"], queryFn: listEventos, refetchInterval: 5000 });
  const items = (query.data ?? []).filter((e) => !tipo || e.tipo === tipo);

  return (
    <section className="platform-page">
      <header className="module-header">
        <div>
          <h2>{t("事件")}</h2>
          <p className="module-description">{t("IP 轮换与法院停摆事件日志。")}</p>
        </div>
      </header>

      <Card className="platform-cards-container">
        <div className="list-card-header">
          <div className="endpoint-toolbar-actions">
            <label className="field-label" htmlFor="eventos-tipo">
              {t("事件类型")}
            </label>
            <Select id="eventos-tipo" value={tipo} onChange={(event) => setTipo(event.target.value)}>
              <option value="">{t("全部类型")}</option>
              {TIPOS.map((item) => (
                <option key={item} value={item}>
                  {item}
                </option>
              ))}
            </Select>
          </div>
        </div>
        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>{t("事件时间")}</th>
                <th>{t("事件类型")}</th>
                <th>{t("事件出口")}</th>
                <th>{t("事件键")}</th>
                <th>{t("事件原因")}</th>
                <th>{t("旧 IP")}</th>
                <th>{t("新 IP")}</th>
              </tr>
            </thead>
            <tbody>
              {items.length === 0 ? (
                <tr>
                  <td colSpan={7} className="muted">
                    {t("暂无事件")}
                  </td>
                </tr>
              ) : null}
              {items.map((e) => (
                <tr key={e.id}>
                  <td>{new Date(e.quando).toLocaleString()}</td>
                  <td>{e.tipo}</td>
                  <td>{e.saida || "-"}</td>
                  <td>
                    {e.tribunais?.length
                      ? e.chave.split(",").map((c, i) => (
                          <div key={c}>
                            <NomeTribunal chave={c} tribunal={e.tribunais?.[i]} />
                          </div>
                        ))
                      : e.chave
                        ? <NomeTribunal chave={e.chave} tribunal={e.tribunal} />
                        : "-"}
                  </td>
                  <td>{e.motivo || "-"}</td>
                  <td>{e.ip_antigo || "-"}</td>
                  <td>{e.ip_novo || "-"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>
    </section>
  );
}
