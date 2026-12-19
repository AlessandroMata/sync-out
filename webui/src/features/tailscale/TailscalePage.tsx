import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "../../components/ui/Button";
import { Card } from "../../components/ui/Card";
import { ToastContainer } from "../../components/ui/Toast";
import { useToast } from "../../hooks/useToast";
import { useI18n } from "../../i18n";
import { formatApiErrorMessage } from "../../lib/error-message";
import { listTailscaleMachines, setTailscaleMachineEgress } from "./api";

const INSTALL_COMMAND = "curl -fsSL <URL>/casa-residencial.sh | sudo bash -s -- <AUTHKEY>";

export function TailscalePage() {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const { toasts, showToast, dismissToast } = useToast();
  const [showHelp, setShowHelp] = useState(false);

  const query = useQuery({ queryKey: ["tailscale-machines"], queryFn: listTailscaleMachines, refetchInterval: 15000 });
  const toggle = useMutation({
    mutationFn: (v: { nome: string; usar: boolean }) => setTailscaleMachineEgress(v.nome, v.usar),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["tailscale-machines"] }),
    onError: (error) => showToast("error", formatApiErrorMessage(error, t)),
  });
  const machines = query.data ?? [];

  return (
    <section className="platform-page">
      <header className="module-header">
        <div>
          <h2>{t("Máquinas Tailscale")}</h2>
          <p className="module-description">{t("Máquinas do Headscale; marque para usar como saída residencial.")}</p>
        </div>
        <Button variant="secondary" onClick={() => setShowHelp((v) => !v)}>
          {t("Como adicionar uma casa")}
        </Button>
      </header>

      {showHelp ? (
        <Card>
          <p>{t("Gere uma chave de pré-autenticação no host do Headscale e rode na máquina nova como root:")}</p>
          <pre>{`docker exec headscale headscale preauthkeys create --user <ID> --reusable --expiration 24h --tags tag:residencial`}</pre>
          <pre>{INSTALL_COMMAND}</pre>
        </Card>
      ) : null}

      <Card>
        {query.isError ? <p>{formatApiErrorMessage(query.error, t)}</p> : null}
        <table className="data-table">
          <thead>
            <tr>
              <th>{t("Máquina")}</th>
              <th>Tailscale IP</th>
              <th>{t("Online")}</th>
              <th>{t("Visto por último")}</th>
              <th>{t("IP público da saída")}</th>
              <th>{t("Usar como saída residencial")}</th>
            </tr>
          </thead>
          <tbody>
            {machines.map((m) => (
              <tr key={m.nome}>
                <td>{m.nome}</td>
                <td>{m.ip}</td>
                <td>
                  <span aria-label={m.online ? "online" : "offline"} style={{ color: m.online ? "#16a34a" : "#9ca3af" }}>
                    ●
                  </span>
                </td>
                <td>{m.last_seen ? new Date(m.last_seen).toLocaleString() : "-"}</td>
                <td>{m.usar_como_saida ? m.ip_publico || "—" : "-"}</td>
                <td>
                  <input
                    type="checkbox"
                    checked={m.usar_como_saida}
                    disabled={toggle.isPending}
                    onChange={(e) => toggle.mutate({ nome: m.nome, usar: e.target.checked })}
                  />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </Card>
      <ToastContainer toasts={toasts} onDismiss={dismissToast} />
    </section>
  );
}
