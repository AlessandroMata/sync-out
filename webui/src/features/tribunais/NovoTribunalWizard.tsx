import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "../../components/ui/Button";
import { Card } from "../../components/ui/Card";
import { Input } from "../../components/ui/Input";
import { Textarea } from "../../components/ui/Textarea";
import { useI18n } from "../../i18n";
import { INTERVALO_MIN, type PatchTribunal, TIPOS, createTribunal, intervaloInvalido, tribunaisErrorMessage } from "./api";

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
      notify("success", t("Tribunal criado"));
      onCreated();
      onClose();
    },
    onError: (e) => notify("error", tribunaisErrorMessage(e)),
  });

  const stepError = (): string | null => {
    if (step === 0 && !CHAVE_RE.test(chave.trim())) return t("Formato da chave: <J.TR>:<SISTEMA> (ex.: 8.05:PJE)");
    if (step === 2) {
      for (const [key, text] of Object.entries(limites)) {
        const n = Number(text);
        if (text.trim() === "") continue;
        const ruim = key === "intervalo_s" ? intervaloInvalido(n) : !Number.isInteger(n) || n < (key === "vagas_por_ip" ? 1 : 0);
        if (ruim) return `${key}: Número inválido`;
      }
    }
    if (step === 3 && !motivo.trim()) return t("O motivo é obrigatório");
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

  const titles = [t("Identificação"), t("Host"), t("Limites"), t("Tipo de saída")];

  return (
    <div className="drawer-overlay" role="dialog" aria-modal="true" onClick={onClose}>
      <Card className="drawer-panel trib-dialog" onClick={(event) => event.stopPropagation()}>
        <div className="drawer-header">
          <div>
            <h3>{t("Novo tribunal")}</h3>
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
              <label className="field-label">{t("Chave")}</label>
              <Input placeholder="8.05:PJE" value={chave} onChange={(event) => setChave(event.target.value)} />
            </div>
            <div className="row-gap-sm">
              <label className="field-label">{t("Nome")}</label>
              <Input placeholder="TJBA-PJe" value={rotulo} onChange={(event) => setRotulo(event.target.value)} />
            </div>
          </div>
        ) : null}

        {step === 1 ? (
          <div className="row-gap-sm">
            <label className="field-label">{t("Hosts (um por linha)")}</label>
            <Textarea rows={5} placeholder="*.tjba.jus.br" value={hosts} onChange={(event) => setHosts(event.target.value)} />
          </div>
        ) : null}

        {step === 2 ? (
          <div className="form-grid">
            {(
              [
                ["vagas_por_ip", t("Vagas por IP")],
                ["teto_diario_por_ip", t("Teto diário (0 = sem teto)")],
                ["descanso_minutos", t("Descanso (minutos)")],
                ["intervalo_s", t("Intervalo (segundos)")],
              ] as const
            ).map(([key, label]) => (
              <div key={key} className="row-gap-sm">
                <label className="field-label">{label}</label>
                <Input
                  type="number"
                  step={key === "intervalo_s" ? 0.1 : 1}
                  min={key === "intervalo_s" ? INTERVALO_MIN : 0}
                  placeholder={t("Vazio = herda o padrão")}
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
              <label className="field-label">{t("Tipos aceitos")}</label>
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
              <span className="trib-sub">{t("Nenhum selecionado = qualquer tipo")}</span>
            </div>
            <div className="row-gap-sm">
              <label className="field-label">{t("Motivo (obrigatório)")}</label>
              <Input value={motivo} onChange={(event) => setMotivo(event.target.value)} />
            </div>
          </div>
        ) : null}

        <div className="endpoint-toolbar-actions" style={{ marginTop: 16 }}>
          <Button variant="ghost" onClick={step === 0 ? onClose : () => setStep(step - 1)}>
            {step === 0 ? t("Cancelar") : t("Voltar")}
          </Button>
          <Button onClick={next} disabled={create.isPending}>
            {step === 3 ? t("Criar") : t("Próximo")}
          </Button>
        </div>
      </Card>
    </div>
  );
}
