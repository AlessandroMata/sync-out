import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "../../components/ui/Button";
import { Card } from "../../components/ui/Card";
import { Input } from "../../components/ui/Input";
import { Textarea } from "../../components/ui/Textarea";
import { useI18n } from "../../i18n";
import { type PatchTribunal, TIPOS, createTribunal, tribunaisErrorMessage } from "./api";

type Props = {
  onClose: () => void;
  onCreated: () => void;
  notify: (tone: "success" | "error", text: string) => void;
};

const CHAVE_RE = /^\d\.\d\d:[A-Z_]+$/;
const splitList = (text: string) =>
  text
    .split(/[\s,;]+/)
    .map((item) => item.trim())
    .filter(Boolean);

export function NovoTribunalWizard({ onClose, onCreated, notify }: Props) {
  const { t } = useI18n();
  const [step, setStep] = useState(0);
  const [chave, setChave] = useState("");
  const [rotulo, setRotulo] = useState("");
  const [hosts, setHosts] = useState("");
  const [limites, setLimites] = useState({ vagas_por_ip: "", teto_diario_por_ip: "", descanso_minutos: "", intervalo_s: "" });
  const [tipos, setTipos] = useState<string[]>([]);
  const [motivo, setMotivo] = useState("");

  const create = useMutation({
    mutationFn: (body: PatchTribunal & { chave: string }) => createTribunal(body),
    onSuccess: () => {
      notify("success", t("法院已创建"));
      onCreated();
      onClose();
    },
    onError: (e) => notify("error", tribunaisErrorMessage(e)),
  });

  const stepError = (): string | null => {
    if (step === 0 && !CHAVE_RE.test(chave.trim())) return t("键格式应为 <J.TR>:<SISTEMA>（例如 8.05:PJE）");
    if (step === 2) {
      for (const [key, text] of Object.entries(limites)) {
        const n = Number(text);
        if (text.trim() !== "" && (!Number.isInteger(n) || n < (key === "vagas_por_ip" ? 1 : 0))) return `${key}: ${t("无效数值")}`;
      }
    }
    if (step === 3 && !motivo.trim()) return t("必须填写原因");
    return null;
  };

  const next = () => {
    const error = stepError();
    if (error) {
      notify("error", error);
      return;
    }
    if (step < 3) {
      setStep(step + 1);
      return;
    }
    const body: PatchTribunal & { chave: string } = { chave: chave.trim(), rotulo: rotulo.trim(), hosts: splitList(hosts), tipos_aceitos: tipos, motivo: motivo.trim() };
    for (const [key, text] of Object.entries(limites)) {
      if (text.trim() !== "") (body as Record<string, unknown>)[key] = Number(text);
    }
    create.mutate(body);
  };

  const titles = [t("标识"), t("主机"), t("限制"), t("出口类型")];

  return (
    <div className="drawer-overlay" role="dialog" aria-modal="true" onClick={onClose}>
      <Card className="drawer-panel trib-dialog" onClick={(event) => event.stopPropagation()}>
        <div className="drawer-header">
          <div>
            <h3>{t("新建法院")}</h3>
            <p>
              {step + 1}/4 · {titles[step]}
            </p>
          </div>
        </div>
        <div className="trib-steps">
          {titles.map((title, i) => (
            <div key={title} className={i <= step ? "trib-step trib-step-on" : "trib-step"} />
          ))}
        </div>

        {step === 0 ? (
          <div className="form-grid single-column">
            <div className="row-gap-sm">
              <label className="field-label">{t("键")}</label>
              <Input placeholder="8.05:PJE" value={chave} onChange={(event) => setChave(event.target.value)} />
            </div>
            <div className="row-gap-sm">
              <label className="field-label">{t("名称")}</label>
              <Input placeholder="TJBA-PJe" value={rotulo} onChange={(event) => setRotulo(event.target.value)} />
            </div>
          </div>
        ) : null}

        {step === 1 ? (
          <div className="row-gap-sm">
            <label className="field-label">{t("主机（每行一个）")}</label>
            <Textarea rows={5} placeholder="*.tjba.jus.br" value={hosts} onChange={(event) => setHosts(event.target.value)} />
          </div>
        ) : null}

        {step === 2 ? (
          <div className="form-grid">
            {(
              [
                ["vagas_por_ip", t("每 IP 名额")],
                ["teto_diario_por_ip", t("每日上限（0 = 无上限）")],
                ["descanso_minutos", t("休息（分钟）")],
                ["intervalo_s", t("间隔（秒）")],
              ] as const
            ).map(([key, label]) => (
              <div key={key} className="row-gap-sm">
                <label className="field-label">{label}</label>
                <Input
                  type="number"
                  placeholder={t("留空 = 继承默认值")}
                  value={limites[key]}
                  onChange={(event) => setLimites((cur) => ({ ...cur, [key]: event.target.value }))}
                />
              </div>
            ))}
          </div>
        ) : null}

        {step === 3 ? (
          <div className="form-grid single-column">
            <div className="row-gap-sm">
              <label className="field-label">{t("接受类型")}</label>
              <div className="trib-badges">
                {TIPOS.map((tipo) => (
                  <label key={tipo} className="trib-check">
                    <input
                      type="checkbox"
                      checked={tipos.includes(tipo)}
                      onChange={() => setTipos((list) => (list.includes(tipo) ? list.filter((x) => x !== tipo) : [...list, tipo]))}
                    />
                    {tipo}
                  </label>
                ))}
              </div>
              <span className="trib-sub">{t("不选 = 任意类型")}</span>
            </div>
            <div className="row-gap-sm">
              <label className="field-label">{t("原因（必填）")}</label>
              <Input value={motivo} onChange={(event) => setMotivo(event.target.value)} />
            </div>
          </div>
        ) : null}

        <div className="endpoint-toolbar-actions" style={{ marginTop: 16 }}>
          <Button variant="ghost" onClick={step === 0 ? onClose : () => setStep(step - 1)}>
            {step === 0 ? t("取消") : t("上一步")}
          </Button>
          <Button onClick={next} disabled={create.isPending}>
            {step === 3 ? t("创建") : t("下一步")}
          </Button>
        </div>
      </Card>
    </div>
  );
}
