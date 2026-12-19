import type { TribunalNome } from "./api";

const SISTEMAS: Record<string, string> = { PJE: "PJe", ESAJ: "eSAJ", EPROC: "Eproc", PROJUDI: "Projudi" };

function sistemaDe(chave: string): string {
  const s = chave.split(":")[1] ?? "";
  return SISTEMAS[s] ?? (s ? s.charAt(0) + s.slice(1).toLowerCase() : "");
}

/** "TJSP · São Paulo (SP) — Eproc"; chave crua quando o tribunal é desconhecido. */
export function tribunalLabel(chave: string, tribunal?: TribunalNome): string {
  if (!tribunal || (!tribunal.sigla && !tribunal.nome)) return chave;
  if (!tribunal.sigla) return tribunal.nome; // fixação de ponte
  const sistema = sistemaDe(chave);
  return `${tribunal.sigla} · ${tribunal.estado} (${tribunal.uf})${sistema ? ` — ${sistema}` : ""}`;
}

const fold = (text: string) => text.normalize("NFD").replace(/\p{Diacritic}/gu, "").toLowerCase();

/** Texto para busca: chave, sigla, nome, estado e UF (sem acento, minúsculo). */
export function tribunalSearchText(chave: string, tribunal?: TribunalNome): string {
  return fold(`${chave} ${tribunal?.sigla ?? ""} ${tribunal?.nome ?? ""} ${tribunal?.estado ?? ""} ${tribunal?.uf ?? ""}`);
}

export const foldText = fold;

export function NomeTribunal({ chave, tribunal }: { chave: string; tribunal?: TribunalNome }) {
  const label = tribunalLabel(chave, tribunal);
  return (
    <>
      <span title={tribunal?.nome || undefined}>{label}</span>
      {label !== chave ? <small className="trib-sub"> {chave}</small> : null}
    </>
  );
}
