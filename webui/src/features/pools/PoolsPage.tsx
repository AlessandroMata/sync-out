import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Badge } from "../../components/ui/Badge";
import { Button } from "../../components/ui/Button";
import { Card } from "../../components/ui/Card";
import { Input } from "../../components/ui/Input";
import { ToastContainer } from "../../components/ui/Toast";
import { useToast } from "../../hooks/useToast";
import { useI18n } from "../../i18n";
import { formatApiErrorMessage } from "../../lib/error-message";
import { listNodes } from "../nodes/api";
import type { NodeSummary } from "../nodes/types";
import { addPoolNodes, createPool, deletePool, listPools, removePoolNodes, updatePool, type Pool } from "./api";

const DEFAULT_COR = "#3b82f6";

function nodeLabel(n: NodeSummary): string {
  return `#${n.numero} ${n.display_tag || n.node_hash.slice(0, 8)}${n.egress_ip ? ` (${n.egress_ip})` : ""}`;
}

export function PoolBadge({ nome, cor }: { nome: string; cor?: string }) {
  if (!nome) {
    return null;
  }
  return <span className="pool-badge" style={{ background: cor || DEFAULT_COR, color: "#fff", padding: "2px 8px", borderRadius: 10, fontSize: 12 }}>{nome}</span>;
}

function MembersPanel({ pool, onDone }: { pool: Pool; onDone: () => void }) {
  const { t } = useI18n();
  const { toasts, showToast, dismissToast } = useToast();
  const [chosen, setChosen] = useState<string[]>([]);
  const all = useQuery({
    queryKey: ["pool-members", pool.nome, pool.nodes],
    queryFn: () => listNodes({ limit: 1000, offset: 0, sort_by: "numero", sort_order: "asc" }),
  });
  const items = all.data?.items ?? [];
  const members = items.filter((n) => n.pool === pool.nome);
  const others = items.filter((n) => n.pool !== pool.nome);
  const toggle = (h: string) => setChosen((c) => (c.includes(h) ? c.filter((x) => x !== h) : [...c, h]));
  const run = useMutation({
    mutationFn: async (remove: boolean) => {
      const hashes = chosen.filter((h) => members.some((m) => m.node_hash === h) === remove);
      if (!hashes.length) return;
      await (remove ? removePoolNodes(pool.nome, hashes) : addPoolNodes(pool.nome, hashes));
    },
    onSuccess: () => {
      setChosen([]);
      onDone();
    },
    onError: (e) => showToast("error", formatApiErrorMessage(e, t)),
  });
  const list = (rows: NodeSummary[]) =>
    rows.map((n) => (
      <label key={n.node_hash} style={{ display: "block" }}>
        <input type="checkbox" checked={chosen.includes(n.node_hash)} onChange={() => toggle(n.node_hash)} /> {nodeLabel(n)}
        {n.pool && n.pool !== pool.nome ? <> <PoolBadge nome={n.pool} /></> : null}
      </label>
    ));
  return (
    <div className="field-grid" style={{ gap: 16 }}>
      <div>
        <h4>{t("Saídas no pool")}</h4>
        <div style={{ maxHeight: 260, overflow: "auto" }}>{list(members)}</div>
        <Button variant="secondary" disabled={run.isPending} onClick={() => run.mutate(true)}>{t("Remover selecionadas")}</Button>
      </div>
      <div>
        <h4>{t("Saídas que podem entrar")}</h4>
        <div style={{ maxHeight: 260, overflow: "auto" }}>{list(others)}</div>
        <Button disabled={run.isPending} onClick={() => run.mutate(false)}>{t("Adicionar selecionadas")}</Button>
      </div>
      <ToastContainer toasts={toasts} onDismiss={dismissToast} />
    </div>
  );
}

export function PoolsPage() {
  const { t } = useI18n();
  const qc = useQueryClient();
  const { toasts, showToast, dismissToast } = useToast();
  const [nome, setNome] = useState("");
  const [descricao, setDescricao] = useState("");
  const [cor, setCor] = useState(DEFAULT_COR);
  const [editando, setEditando] = useState("");
  const [aberto, setAberto] = useState("");
  const pools = useQuery({ queryKey: ["pools"], queryFn: listPools, refetchInterval: 15000 });
  const refresh = async () => {
    await qc.invalidateQueries({ queryKey: ["pools"] });
    await qc.invalidateQueries({ queryKey: ["pool-members"] });
    await qc.invalidateQueries({ queryKey: ["nodes"] });
  };
  const onError = (e: unknown) => showToast("error", formatApiErrorMessage(e, t));
  const save = useMutation({
    mutationFn: () => (editando ? updatePool(editando, { descricao, cor }) : createPool({ nome: nome.trim(), descricao, cor })),
    onSuccess: async () => {
      setEditando("");
      setNome("");
      setDescricao("");
      setCor(DEFAULT_COR);
      await refresh();
    },
    onError,
  });
  const remove = useMutation({
    mutationFn: async (p: Pool) => {
      if (p.nodes > 0 && !window.confirm(t("O pool ainda tem saídas. Excluir e desassociá-las?"))) return;
      await deletePool(p.nome, p.nodes > 0);
    },
    onSuccess: refresh,
    onError,
  });
  const edit = (p: Pool) => {
    setEditando(p.nome);
    setNome(p.nome);
    setDescricao(p.descricao);
    setCor(p.cor || DEFAULT_COR);
  };
  return (
    <div className="page-stack">
      <Card>
        <div className="field-grid">
          <div className="row-gap-sm">
            <label className="field-label">{t("Nome do pool")}</label>
            <Input value={nome} disabled={Boolean(editando)} placeholder="domestico" onChange={(e) => setNome(e.target.value)} />
          </div>
          <div className="row-gap-sm">
            <label className="field-label">{t("Descrição do pool")}</label>
            <Input value={descricao} onChange={(e) => setDescricao(e.target.value)} />
          </div>
          <div className="row-gap-sm">
            <label className="field-label">{t("Cor do pool")}</label>
            <input type="color" value={cor} onChange={(e) => setCor(e.target.value)} />
          </div>
        </div>
        <Button disabled={save.isPending || !nome.trim()} onClick={() => save.mutate()}>{editando ? t("Salvar") : t("Criar pool")}</Button>
        {editando ? <Button variant="secondary" onClick={() => { setEditando(""); setNome(""); setDescricao(""); }}>{t("Cancelar")}</Button> : null}
      </Card>
      <Card>
        <table className="data-table" style={{ width: "100%" }}>
          <thead>
            <tr>
              <th>{t("Pools")}</th>
              <th>{t("Descrição do pool")}</th>
              <th>{t("Saídas")}</th>
              <th>{t("Online")}</th>
              <th>{t("Caíram")}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {(pools.data ?? []).map((p) => (
              <tr key={p.nome}>
                <td><PoolBadge nome={p.nome} cor={p.cor} /></td>
                <td>{p.descricao}</td>
                <td>{p.nodes}</td>
                <td><Badge variant="success">{p.no_ar}</Badge></td>
                <td><Badge variant={p.caiu ? "warning" : "muted"}>{p.caiu}</Badge></td>
                <td>
                  <Button variant="secondary" onClick={() => setAberto(aberto === p.nome ? "" : p.nome)}>{t("Saídas no pool")}</Button>{" "}
                  <Button variant="secondary" onClick={() => edit(p)}>{t("Editar")}</Button>{" "}
                  <Button variant="secondary" onClick={() => remove.mutate(p)}>{t("Excluir pool")}</Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </Card>
      {pools.data?.filter((p) => p.nome === aberto).map((p) => <Card key={p.nome}><MembersPanel pool={p} onDone={refresh} /></Card>)}
      <ToastContainer toasts={toasts} onDismiss={dismissToast} />
    </div>
  );
}
