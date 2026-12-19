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
          <h2>{t("Tailscale 机器")}</h2>
          <p className="module-description">{t("Headscale 中的机器；勾选后作为住宅出口使用。")}</p>
        </div>
        <Button variant="secondary" onClick={() => setShowHelp((v) => !v)}>
          {t("如何添加一户")}
        </Button>
      </header>

      {showHelp ? (
        <Card>
          <p>{t("在 Headscale 主机生成预授权密钥，然后在新机器上以 root 运行：")}</p>
          <pre>{`docker exec headscale headscale preauthkeys create --user <ID> --reusable --expiration 24h --tags tag:residencial`}</pre>
          <pre>{INSTALL_COMMAND}</pre>
        </Card>
      ) : null}

      <Card>
        {query.isError ? <p>{formatApiErrorMessage(query.error, t)}</p> : null}
        <table className="data-table">
          <thead>
            <tr>
              <th>{t("机器名")}</th>
              <th>Tailscale IP</th>
              <th>{t("在线")}</th>
              <th>{t("最后在线")}</th>
              <th>{t("出口公网 IP")}</th>
              <th>{t("用作住宅出口")}</th>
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
