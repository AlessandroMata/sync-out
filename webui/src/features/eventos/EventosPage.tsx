import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Card } from "../../components/ui/Card";
import { Select } from "../../components/ui/Select";
import { useI18n } from "../../i18n";
import { NomeTribunal } from "../tribunais/nome";
import { listEventos } from "./api";

const TIPOS = ["rotacao_iniciada", "rotacao_concluida", "rotacao_falhou", "tribunal_parado", "ip_duplicado", "reserva_realocada", "ip_unico_falhou", "ip_proibido"];

export function EventosPage() {
  const { t } = useI18n();
  const [tipo, setTipo] = useState("");
  const query = useQuery({ queryKey: ["eventos"], queryFn: listEventos, refetchInterval: 5000 });
  const items = (query.data ?? []).filter((e) => !tipo || e.tipo === tipo);

  return (
    <section className="platform-page">
      <header className="module-header">
        <div>
          <h2>{t("Eventos")}</h2>
          <p className="module-description">{t("Registro de rotações de IP e tribunais parados.")}</p>
        </div>
      </header>

      <Card className="platform-cards-container">
        <div className="list-card-header">
          <div className="endpoint-toolbar-actions">
            <label className="field-label" htmlFor="eventos-tipo">
              {t("Tipo de evento")}
            </label>
            <Select id="eventos-tipo" value={tipo} onChange={(event) => setTipo(event.target.value)}>
              <option value="">{t("Todos os tipos")}</option>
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
                <th>{t("Quando")}</th>
                <th>{t("Tipo de evento")}</th>
                <th>{t("Saída")}</th>
                <th>{t("Chave")}</th>
                <th>{t("Motivo")}</th>
                <th>{t("IP antigo")}</th>
                <th>{t("IP novo")}</th>
              </tr>
            </thead>
            <tbody>
              {items.length === 0 ? (
                <tr>
                  <td colSpan={7} className="muted">
                    {t("Nenhum evento")}
                  </td>
                </tr>
              ) : null}
              {items.map((e) => (
                <tr key={e.id}>
                  <td>{new Date(e.quando).toLocaleString()}</td>
                  <td>{e.tipo}</td>
                  <td>{e.saida || "—"}</td>
                  <td>
                    {e.tribunais?.length
                      ? e.chave.split(",").map((c, i) => (
                          <div key={c}>
                            <NomeTribunal chave={c} tribunal={e.tribunais?.[i]} />
                          </div>
                        ))
                      : e.chave
                        ? <NomeTribunal chave={e.chave} tribunal={e.tribunal} />
                        : "—"}
                  </td>
                  <td>{e.motivo || "—"}</td>
                  <td>{e.ip_antigo || "—"}</td>
                  <td>{e.ip_novo || "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>
    </section>
  );
}
