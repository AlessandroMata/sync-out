import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Pencil, Plus, Trash2, X } from "lucide-react";
import { useState, type FormEvent } from "react";
import { Button } from "../../components/ui/Button";
import { Card } from "../../components/ui/Card";
import { Input } from "../../components/ui/Input";
import { ToastContainer } from "../../components/ui/Toast";
import { useToast } from "../../hooks/useToast";
import { useI18n } from "../../i18n";
import { formatApiErrorMessage } from "../../lib/error-message";
import { createPool, deletePool, listPools, updatePool, type Pool } from "./api";

const DEFAULT_COR = "#3b82f6";

export function PoolBadge({ nome, cor }: { nome: string; cor?: string }) {
  if (!nome) {
    return null;
  }
  return <span className="pool-badge" style={{ background: cor || DEFAULT_COR }}>{nome}</span>;
}

type Form = { editando: string; nome: string; descricao: string; cor: string };

export function PoolsBar({ selected, onSelect }: { selected: string; onSelect: (nome: string) => void }) {
  const { t } = useI18n();
  const qc = useQueryClient();
  const { toasts, showToast, dismissToast } = useToast();
  const [form, setForm] = useState<Form | null>(null);
  const pools = useQuery({ queryKey: ["pools"], queryFn: listPools, refetchInterval: 15000 });
  const refresh = async () => {
    await qc.invalidateQueries({ queryKey: ["pools"] });
    await qc.invalidateQueries({ queryKey: ["nodes"] });
  };
  const onError = (e: unknown) => showToast("error", formatApiErrorMessage(e, t));
  const save = useMutation({
    mutationFn: (f: Form) =>
      f.editando ? updatePool(f.editando, { descricao: f.descricao, cor: f.cor }) : createPool({ nome: f.nome.trim(), descricao: f.descricao, cor: f.cor }),
    onSuccess: async () => {
      setForm(null);
      await refresh();
    },
    onError,
  });
  const remove = useMutation({
    mutationFn: async (p: Pool) => {
      if (!window.confirm(p.nodes > 0 ? t("O pool ainda tem saídas. Excluir e desassociá-las?") : t("Excluir pool") + ` ${p.nome}?`)) return false;
      await deletePool(p.nome, p.nodes > 0);
      return true;
    },
    onSuccess: async (done, p) => {
      if (done && selected === p.nome) onSelect("");
      await refresh();
    },
    onError,
  });
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (form) save.mutate(form);
  };
  const list = pools.data ?? [];
  return (
    <>
    <Card className="pools-bar">
      <div className="pools-bar-head">
        <h3>{t("Pools")}</h3>
        <Button size="sm" onClick={() => setForm({ editando: "", nome: "", descricao: "", cor: DEFAULT_COR })}>
          <Plus size={14} /> {t("Novo pool")}
        </Button>
      </div>
      <div className="pools-chips">
        {list.length ? (
          <button type="button" className={`pool-chip${selected ? "" : " pool-chip-active"}`} onClick={() => onSelect("")}>
            {t("Todas")}
          </button>
        ) : (
          <span className="muted">{t("Nenhum pool criado")}</span>
        )}
        {list.map((p) => (
          <div key={p.nome} className={`pool-chip${selected === p.nome ? " pool-chip-active" : ""}`} title={p.descricao}>
            <button type="button" className="pool-chip-main" onClick={() => onSelect(selected === p.nome ? "" : p.nome)}>
              <span className="pool-dot" style={{ background: p.cor || DEFAULT_COR }} />
              <strong>{p.nome}</strong>
              <span>{p.nodes} {t("saídas")}</span>
              <span className="pool-up">{p.no_ar} {t("no ar")}</span>
              {p.caiu ? <span className="pool-down">{p.caiu} {t("caíram")}</span> : null}
            </button>
            <button type="button" className="pool-chip-act" aria-label={t("Editar")} onClick={() => setForm({ editando: p.nome, nome: p.nome, descricao: p.descricao, cor: p.cor || DEFAULT_COR })}>
              <Pencil size={13} />
            </button>
            <button type="button" className="pool-chip-act" aria-label={t("Excluir pool")} onClick={() => remove.mutate(p)}>
              <Trash2 size={13} />
            </button>
          </div>
        ))}
      </div>
    </Card>
      {form ? (
        <div className="modal-overlay" role="dialog" aria-modal="true" aria-label={t("Novo pool")}>
          <Card className="modal-card pool-modal">
            <div className="modal-header">
              <h3>{form.editando ? t("Editar") + ` ${form.editando}` : t("Novo pool")}</h3>
              <Button variant="ghost" size="sm" onClick={() => setForm(null)} aria-label={t("Fechar")}>
                <X size={16} />
              </Button>
            </div>
            <form className="form-grid single-column" onSubmit={submit}>
              <div className="field-group">
                <label className="field-label" htmlFor="pool-nome">{t("Nome do pool")}</label>
                <Input id="pool-nome" value={form.nome} disabled={Boolean(form.editando)} placeholder="domestico" onChange={(e) => setForm({ ...form, nome: e.target.value })} />
              </div>
              <div className="field-group">
                <label className="field-label" htmlFor="pool-desc">{t("Descrição do pool")}</label>
                <Input id="pool-desc" value={form.descricao} onChange={(e) => setForm({ ...form, descricao: e.target.value })} />
              </div>
              <div className="field-group">
                <label className="field-label" htmlFor="pool-cor">{t("Cor do pool")}</label>
                <input id="pool-cor" type="color" value={form.cor} onChange={(e) => setForm({ ...form, cor: e.target.value })} />
              </div>
              <div className="detail-actions" style={{ justifyContent: "flex-end" }}>
                <Button type="submit" disabled={save.isPending || !form.nome.trim()}>{form.editando ? t("Salvar") : t("Criar pool")}</Button>
                <Button variant="secondary" onClick={() => setForm(null)}>{t("Cancelar")}</Button>
              </div>
            </form>
          </Card>
        </div>
      ) : null}
      <ToastContainer toasts={toasts} onDismiss={dismissToast} />
    </>
  );
}
