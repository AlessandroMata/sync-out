import { listPools } from "../pools/api";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Save, Trash2, X } from "lucide-react";
import { useState } from "react";
import { Badge } from "../../components/ui/Badge";
import { Button } from "../../components/ui/Button";
import { Card } from "../../components/ui/Card";
import { Input } from "../../components/ui/Input";
import { Textarea } from "../../components/ui/Textarea";
import { useI18n } from "../../i18n";
import {
  type CentralTribunal,
  type Divergencia,
  type Estatisticas,
  type PatchTribunal,
  type Tribunal,
  TIPOS,
  aplicarCentral,
  deleteTribunal,
  getEstatisticas,
  getHistorico,
  patchTribunal,
  tribunaisErrorMessage,
  unblock,
} from "./api";
import { formatCountdown } from "./countdown";
import { tribunalLabel } from "./nome";

type Tab = "stats" | "hist" | "bloq";
type Notify = (tone: "success" | "error", text: string) => void;

type Props = {
  tribunal: Tribunal;
  central?: CentralTribunal;
  divergencias: Divergencia[];
  now: number;
  onClose: () => void;
  onChanged: () => void;
  notify: Notify;
};

const splitList = (text: string) =>
  text
    .split(/[\s,;]+/)
    .map((item) => item.trim())
    .filter(Boolean);

// 0 = sem teto, então remover o teto também é um aumento.
const raisesTeto = (cur: number, next: number) => next !== cur && (next === 0 || (cur !== 0 && next > cur));

function StatsChart({ stats }: { stats: Estatisticas }) {
  const { t } = useI18n();
  const bad = (p: Estatisticas["serie"][number]) => Object.values(p.recusas).reduce((a, b) => a + b, 0);
  const max = Math.max(1, ...stats.serie.map((p) => p.reservas + bad(p)));
  return (
    <div>
      <div className="trib-totals">
        <span>
          {t("预约")}: <strong>{stats.totais.reservas}</strong>
        </span>
        <span>
          {t("拒绝")}: <strong>{stats.totais.recusas_total}</strong>
          {Object.entries(stats.totais.recusas).map(([code, n]) => (
            <Badge key={code} variant="danger" style={{ marginLeft: 4 }}>
              {code} {n}
            </Badge>
          ))}
        </span>
        <span>
          {t("封锁")}: <strong>{stats.totais.bloqueios}</strong>
        </span>
        <span>
          {t("连接")}: <strong>{stats.totais.conexoes}</strong>
        </span>
      </div>
      <div className="trib-bars" role="img" aria-label={t("每小时预约与拒绝")}>
        {stats.serie.map((p) => (
          <div
            key={p.hora}
            className="trib-bar"
            title={`${new Date(p.hora).toLocaleString()} — ${t("预约")} ${p.reservas}, ${t("拒绝")} ${bad(p)}, ${t("连接")} ${p.conexoes}`}
          >
            <div className="trib-bar-ok" style={{ height: `${(p.reservas / max) * 100}%` }} />
            <div className="trib-bar-bad" style={{ height: `${(bad(p) / max) * 100}%` }} />
          </div>
        ))}
      </div>
      <div className="trib-axis">
        <span>{stats.serie.length ? new Date(stats.serie[0].hora).toLocaleString() : ""}</span>
        <span>{t("现在")}</span>
      </div>
    </div>
  );
}

export function TribunalDrawer({ tribunal, central, divergencias, now, onClose, onChanged, notify }: Props) {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const cur = tribunal.limites;
  const [rotulo, setRotulo] = useState(tribunal.rotulo);
  const [hosts, setHosts] = useState(tribunal.hosts.join("\n"));
  const [vagas, setVagas] = useState(String(cur.vagas_por_ip));
  const [teto, setTeto] = useState(String(cur.teto_diario_por_ip));
  const [descanso, setDescanso] = useState(String(cur.descanso_minutos));
  const [intervalo, setIntervalo] = useState(String(cur.intervalo_s));
  const [tipos, setTipos] = useState<string[]>(tribunal.tipos_aceitos);
  const [poolsAceitos, setPoolsAceitos] = useState<string[]>(tribunal.pools_aceitos ?? []);
  const poolsQuery = useQuery({ queryKey: ["pools"], queryFn: listPools });
  const [ativo, setAtivo] = useState(tribunal.ativo);
  const [motivo, setMotivo] = useState("");
  const [confirm, setConfirm] = useState<{ key: string; stats: Estatisticas } | null>(null);
  const [tab, setTab] = useState<Tab>("stats");
  const [janela, setJanela] = useState<"24h" | "7d">("24h");

  const statsQuery = useQuery({
    queryKey: ["tribunal-stats", tribunal.chave, janela],
    queryFn: () => getEstatisticas(tribunal.chave, janela),
    refetchInterval: 30_000,
  });
  const histQuery = useQuery({
    queryKey: ["tribunal-hist", tribunal.chave],
    queryFn: () => getHistorico(tribunal.chave),
    enabled: tab === "hist",
  });

  const buildPatch = (): Omit<PatchTribunal, "motivo"> | string => {
    const body: Omit<PatchTribunal, "motivo"> = {};
    if (rotulo !== tribunal.rotulo) body.rotulo = rotulo;
    const hostList = splitList(hosts);
    if (hostList.join(",") !== tribunal.hosts.join(",")) body.hosts = hostList;
    const nums: [keyof Omit<PatchTribunal, "motivo">, string, number, number][] = [
      ["vagas_por_ip", vagas, cur.vagas_por_ip, 1],
      ["teto_diario_por_ip", teto, cur.teto_diario_por_ip, 0],
      ["descanso_minutos", descanso, cur.descanso_minutos, 0],
      ["intervalo_s", intervalo, cur.intervalo_s, 0],
    ];
    for (const [key, text, old, min] of nums) {
      const n = Number(text);
      if (text.trim() === "" || !Number.isInteger(n) || n < min) {
        return `${key} >= ${min}`;
      }
      if (n !== old) (body as Record<string, number>)[key] = n;
    }
    if ([...tipos].sort().join(",") !== [...tribunal.tipos_aceitos].sort().join(",")) body.tipos_aceitos = tipos;
    if ([...poolsAceitos].sort().join(",") !== [...(tribunal.pools_aceitos ?? [])].sort().join(",")) body.pools_aceitos = poolsAceitos;
    if (ativo !== tribunal.ativo) body.ativo = ativo;
    return body;
  };

  const apply = useMutation({
    mutationFn: (body: Omit<PatchTribunal, "motivo">) => patchTribunal(tribunal.chave, { ...body, motivo: motivo.trim() }),
    onSuccess: () => {
      notify("success", t("已保存"));
      setMotivo("");
      setConfirm(null);
      onChanged();
      void queryClient.invalidateQueries({ queryKey: ["tribunal-hist", tribunal.chave] });
    },
    onError: (e) => notify("error", tribunaisErrorMessage(e)),
  });

  const remove = useMutation({
    mutationFn: () => deleteTribunal(tribunal.chave, motivo.trim()),
    onSuccess: () => {
      notify("success", t("已删除"));
      onChanged();
      onClose();
    },
    onError: (e) => notify("error", tribunaisErrorMessage(e)),
  });

  const applyCentral = useMutation({
    mutationFn: () => aplicarCentral(tribunal.chave, motivo.trim()),
    onSuccess: () => {
      notify("success", t("已应用中央配置"));
      onChanged();
      void queryClient.invalidateQueries({ queryKey: ["tribunal-hist", tribunal.chave] });
      onClose(); // o formulário local parte dos valores antigos: reabrir com os novos
    },
    onError: (e) => notify("error", tribunaisErrorMessage(e)),
  });
  const divCampos = new Set(divergencias.map((d) => d.campo));
  const centralVal = (value: unknown): string => {
    if (value === null || value === undefined) return `— (${t("保持当前值")})`;
    if (Array.isArray(value)) return value.length ? value.join(", ") : "∅";
    if (typeof value === "boolean") return value ? t("启用") : t("已停用");
    return String(value);
  };
  const hint = (campo: string, value: unknown) =>
    central ? (
      <span className={`trib-sub trib-central${divCampos.has(campo) ? " trib-diverge" : ""}`}>
        {t("中央")}: {centralVal(campo === "rotulo" && !value ? null : value)}
      </span>
    ) : null;
  const release = useMutation({
    mutationFn: (saida: string) => unblock(saida, tribunal.chave),
    onSuccess: () => {
      notify("success", t("已解除封锁"));
      onChanged();
    },
    onError: (e) => notify("error", tribunaisErrorMessage(e)),
  });

  const save = async () => {
    const body = buildPatch();
    if (typeof body === "string") {
      notify("error", body);
      return;
    }
    if (Object.keys(body).length === 0) {
      notify("error", t("没有修改"));
      return;
    }
    if (!motivo.trim()) {
      notify("error", t("必须填写原因"));
      return;
    }
    const raising =
      (body.vagas_por_ip !== undefined && body.vagas_por_ip > cur.vagas_por_ip) ||
      (body.teto_diario_por_ip !== undefined && raisesTeto(cur.teto_diario_por_ip, body.teto_diario_por_ip));
    const key = JSON.stringify(body);
    if (raising && confirm?.key !== key) {
      try {
        const stats = await queryClient.fetchQuery({
          queryKey: ["tribunal-stats", tribunal.chave, "24h"],
          queryFn: () => getEstatisticas(tribunal.chave, "24h"),
          staleTime: 0,
        });
        setConfirm({ key, stats });
      } catch (e) {
        notify("error", tribunaisErrorMessage(e));
      }
      return;
    }
    apply.mutate(body);
  };

  const toggleTipo = (tipo: string) =>
    setTipos((list) => (list.includes(tipo) ? list.filter((x) => x !== tipo) : [...list, tipo]));
  const tabs: [Tab, string][] = [
    ["stats", t("统计")],
    ["hist", t("历史")],
    ["bloq", t("封锁")],
  ];
  const origemVariant = { manual: "neutral", deploy: "info", regra: "accent", central: "info" } as const;

  return (
    <div className="drawer-overlay" role="dialog" aria-modal="true" aria-label={tribunal.chave} onClick={onClose}>
      <Card className="drawer-panel" onClick={(event) => event.stopPropagation()}>
        <div className="drawer-header">
          <div>
            <h3>{tribunalLabel(tribunal.chave, tribunal.tribunal) === tribunal.chave ? tribunal.rotulo || tribunal.chave : tribunalLabel(tribunal.chave, tribunal.tribunal)}</h3>
            <p>
              {tribunal.chave}
              {tribunal.rotulo ? ` · ${tribunal.rotulo}` : ""}
            </p>
          </div>
          <div className="drawer-header-actions">
            <Button variant="ghost" size="sm" aria-label={t("关闭")} onClick={onClose}>
              <X size={16} />
            </Button>
          </div>
        </div>

        <div className="form-grid">
          <div className="row-gap-sm">
            <label className="field-label">{t("名称")}</label>
            <Input value={rotulo} onChange={(event) => setRotulo(event.target.value)} />
            {hint("rotulo", central?.rotulo)}
          </div>
          <div className="row-gap-sm">
            <label className="field-label">{t("每 IP 名额")}</label>
            <Input type="number" min={1} value={vagas} onChange={(event) => setVagas(event.target.value)} />
            {hint("vagas_por_ip", central?.vagas_por_ip)}
          </div>
          <div className="row-gap-sm">
            <label className="field-label">{t("每日上限（0 = 无上限）")}</label>
            <Input type="number" min={0} value={teto} onChange={(event) => setTeto(event.target.value)} />
            {hint("teto_diario_por_ip", central?.teto_diario_por_ip)}
          </div>
          <div className="row-gap-sm">
            <label className="field-label">{t("休息（分钟）")}</label>
            <Input type="number" min={0} value={descanso} onChange={(event) => setDescanso(event.target.value)} />
            {hint("descanso_minutos", central?.descanso_minutos)}
          </div>
          <div className="row-gap-sm">
            <label className="field-label">{t("间隔（秒）")}</label>
            <Input type="number" min={0} value={intervalo} onChange={(event) => setIntervalo(event.target.value)} />
            {hint("intervalo_s", central?.intervalo_s)}
          </div>
          <div className="row-gap-sm">
            <label className="field-label">{t("接受类型")}</label>
            <div className="trib-badges">
              {TIPOS.map((tipo) => (
                <label key={tipo} className="trib-check">
                  <input type="checkbox" checked={tipos.includes(tipo)} onChange={() => toggleTipo(tipo)} />
                  {tipo}
                </label>
              ))}
            </div>
            <span className="trib-sub">{t("不选 = 任意类型")}</span>
            {hint("tipos_aceitos", central?.tipos_aceitos)}
          </div>
          <div className="row-gap-sm">
            <label className="field-label">{t("接受池")}</label>
            <div className="trib-badges">
              {(poolsQuery.data ?? []).map((p) => (
                <label key={p.nome} className="trib-check">
                  <input
                    type="checkbox"
                    checked={poolsAceitos.includes(p.nome)}
                    onChange={() => setPoolsAceitos((cur) => (cur.includes(p.nome) ? cur.filter((x) => x !== p.nome) : [...cur, p.nome]))}
                  />
                  {p.nome}
                </label>
              ))}
            </div>
            <span className="trib-sub">{t("不选 = 任意池")}</span>
          </div>
          <div className="row-gap-sm field-span-2">
            <label className="field-label">{t("主机（每行一个）")}</label>
            <Textarea rows={3} value={hosts} onChange={(event) => setHosts(event.target.value)} />
            {hint("hosts", central?.hosts)}
          </div>
          <div className="row-gap-sm">
            <label className="trib-check">
              <input type="checkbox" checked={ativo} onChange={(event) => setAtivo(event.target.checked)} />
              {t("启用")}
            </label>
            {hint("ativo", central?.ativo)}
          </div>
          <div className="row-gap-sm field-span-2">
            <label className="field-label">{t("原因（必填）")}</label>
            <Input value={motivo} onChange={(event) => setMotivo(event.target.value)} />
          </div>
        </div>

        {central ? (
          <div className="callout trib-confirm">
            <div>
              <strong>{t("中央配置")}</strong>
              <p>
                {t("来源")}: {central.fonte || "-"} · {t("可信度")}: {central.confianca ?? "-"} · {t("更新者")}: {central.atualizado_por || "-"}
                {central.atualizado_em ? ` (${String(central.atualizado_em)})` : ""} · {t("原因")}: {central.motivo || "-"}
              </p>
              <Button
                variant="secondary"
                size="sm"
                disabled={applyCentral.isPending}
                onClick={() => (motivo.trim() ? applyCentral.mutate() : notify("error", t("必须填写原因")))}
              >
                {t("应用中央配置")}
              </Button>
            </div>
          </div>
        ) : null}

        {confirm ? (
          <div className="callout trib-confirm">
            <div>
              <strong>{t("提高限制前，请查看最近 24 小时的吞吐量")}</strong>
              <p>
                {t("预约")}: {confirm.stats.totais.reservas} (~{(confirm.stats.totais.reservas / 24).toFixed(1)}/h) · {t("拒绝")}:{" "}
                {confirm.stats.totais.recusas_total}
                {Object.entries(confirm.stats.totais.recusas).map(([code, n]) => ` · ${code} ${n}`)}
              </p>
              <div className="endpoint-toolbar-actions">
                <Button variant="ghost" size="sm" onClick={() => setConfirm(null)}>
                  {t("取消")}
                </Button>
                <Button size="sm" disabled={apply.isPending} onClick={save}>
                  {t("确认提高")}
                </Button>
              </div>
            </div>
          </div>
        ) : null}

        <div className="endpoint-toolbar-actions" style={{ marginTop: 12 }}>
          <Button size="sm" onClick={save} disabled={apply.isPending || confirm !== null}>
            <Save size={16} />
            {t("保存")}
          </Button>
          <Button
            variant="danger"
            size="sm"
            disabled={remove.isPending}
            onClick={() => {
              if (!motivo.trim()) {
                notify("error", t("必须填写原因"));
              } else if (window.confirm(t("确定删除该法院吗？"))) {
                remove.mutate();
              }
            }}
          >
            <Trash2 size={16} />
            {t("删除")}
          </Button>
        </div>

        <div className="segmented-control trib-tabs" role="tablist">
          {tabs.map(([key, label]) => (
            <button
              key={key}
              type="button"
              role="tab"
              aria-selected={tab === key}
              className="segmented-control-option platform-detail-tab"
              onClick={() => setTab(key)}
            >
              <span>{label}</span>
            </button>
          ))}
        </div>

        {tab === "stats" ? (
          <div>
            <div className="segmented-control" style={{ marginTop: 10 }}>
              {(["24h", "7d"] as const).map((w) => (
                <button
                  key={w}
                  type="button"
                  aria-selected={janela === w}
                  className="segmented-control-option"
                  onClick={() => setJanela(w)}
                >
                  <span>{w}</span>
                </button>
              ))}
            </div>
            {statsQuery.data ? <StatsChart stats={statsQuery.data} /> : <p>{t("加载中...")}</p>}
          </div>
        ) : null}

        {tab === "hist" ? (
          <div className="data-table-wrap">
            <table className="data-table" style={{ minWidth: 640 }}>
              <thead>
                <tr>
                  <th>{t("时间")}</th>
                  <th>{t("操作者")}</th>
                  <th>{t("来源")}</th>
                  <th>{t("修改")}</th>
                  <th>{t("原因")}</th>
                </tr>
              </thead>
              <tbody>
                {(histQuery.data ?? []).map((h) => (
                  <tr key={h.id}>
                    <td>{new Date(h.quando * 1000).toLocaleString()}</td>
                    <td>{h.autor}</td>
                    <td>
                      <Badge variant={origemVariant[h.origem] ?? "neutral"}>{h.origem}</Badge>
                    </td>
                    <td>
                      {h.campo}: {h.antes || "∅"} → {h.depois || "∅"}
                    </td>
                    <td>{h.motivo}</td>
                  </tr>
                ))}
                {histQuery.data?.length === 0 ? (
                  <tr>
                    <td colSpan={5}>{t("暂无历史")}</td>
                  </tr>
                ) : null}
              </tbody>
            </table>
          </div>
        ) : null}

        {tab === "bloq" ? (
          <div className="data-table-wrap">
            <table className="data-table" style={{ minWidth: 520 }}>
              <thead>
                <tr>
                  <th>{t("出口")}</th>
                  <th>IP</th>
                  <th>{t("剩余")}</th>
                  <th>{t("原因")}</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {tribunal.bloqueios.map((b) => (
                  <tr key={b.saida}>
                    <td>{b.saida_tag || b.saida.slice(0, 8)}</td>
                    <td>{b.ip}</td>
                    <td>{formatCountdown(b.ate, now)}</td>
                    <td>{b.motivo}</td>
                    <td>
                      <Button variant="secondary" size="sm" disabled={release.isPending} onClick={() => release.mutate(b.saida)}>
                        {t("解除")}
                      </Button>
                    </td>
                  </tr>
                ))}
                {tribunal.bloqueios.length === 0 ? (
                  <tr>
                    <td colSpan={5}>{t("没有活动封锁")}</td>
                  </tr>
                ) : null}
              </tbody>
            </table>
          </div>
        ) : null}
      </Card>
    </div>
  );
}
