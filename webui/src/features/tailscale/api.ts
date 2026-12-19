import { getStoredAuthToken } from "../auth/auth-store";
import { apiRequest } from "../../lib/api-client";

export type TailscaleMachine = {
  id: string;
  nome: string;
  ip: string;
  online: boolean;
  last_seen?: string;
  tags: string[];
  usar_como_saida: boolean;
  ip_publico?: string;
};

export async function listTailscaleMachines(): Promise<TailscaleMachine[]> {
  const data = await apiRequest<{ maquinas: TailscaleMachine[] | null }>("/api/v1/tailscale/maquinas");
  return data.maquinas ?? [];
}

export async function setTailscaleMachineEgress(nome: string, usar: boolean): Promise<void> {
  await apiRequest(`/api/v1/tailscale/maquinas/${encodeURIComponent(nome)}`, {
    method: "PUT",
    body: { usar_como_saida: usar },
  });
}

export type TailscaleChave = {
  id: string;
  prefixo: string;
  reutilizavel: boolean;
  efemera: boolean;
  usada: boolean;
  status: "ativa" | "usada" | "expirada";
  expira_em: string;
  criada_em: string;
  tags: string[];
  descricao: string;
  criado_por: string;
  node?: string;
};

export type CriarChaveResp = TailscaleChave & { chave: string; comando: string };

export type TailscaleInstalador = {
  id: string;
  nome: string;
  estado: "aguardando_instalacao" | "conectado" | "saida_no_ar" | "expirado";
  ip?: string;
  ip_publico?: string;
  expira_em: string;
  criado_em: number;
  baixavel: boolean;
};

export type TailscaleHistorico = { id: number; quem: string; quando: number; acao: string; maquina: string; motivo: string };

export type SistemaOperacional = "linux" | "windows" | "macos" | "deb";

const base = "/api/v1/tailscale";

export async function listTailscaleChaves(): Promise<TailscaleChave[]> {
  const d = await apiRequest<{ chaves: TailscaleChave[] | null }>(`${base}/chaves`);
  return d.chaves ?? [];
}

export function criarTailscaleChave(v: { descricao: string; reutilizavel: boolean; validade_horas: number }) {
  return apiRequest<CriarChaveResp>(`${base}/chaves`, { method: "POST", body: v });
}

export async function expirarTailscaleChave(id: string): Promise<void> {
  await apiRequest(`${base}/chaves/${encodeURIComponent(id)}/expirar`, { method: "POST", body: {} });
}

export async function aprovarTailscaleMaquina(v: { chave_maquina: string; descricao: string }): Promise<void> {
  await apiRequest(`${base}/aprovar`, { method: "POST", body: v });
}

export async function renomearTailscaleMaquina(id: string, nome: string): Promise<void> {
  await apiRequest(`${base}/maquinas/${encodeURIComponent(id)}/renomear`, { method: "POST", body: { nome } });
}

export async function expirarTailscaleMaquina(id: string): Promise<void> {
  await apiRequest(`${base}/maquinas/${encodeURIComponent(id)}/expirar`, { method: "POST", body: {} });
}

export async function removerTailscaleMaquina(id: string, motivo: string): Promise<void> {
  await apiRequest(`${base}/maquinas/${encodeURIComponent(id)}?motivo=${encodeURIComponent(motivo)}`, { method: "DELETE" });
}

export async function listTailscaleHistorico(): Promise<TailscaleHistorico[]> {
  const d = await apiRequest<{ historico: TailscaleHistorico[] | null }>(`${base}/historico`);
  return d.historico ?? [];
}

export async function listTailscaleInstaladores(): Promise<TailscaleInstalador[]> {
  const d = await apiRequest<{ instaladores: TailscaleInstalador[] | null }>(`${base}/instaladores`);
  return d.instaladores ?? [];
}

export function criarTailscaleInstalador(v: { nome: string; validade_horas: number }) {
  return apiRequest<TailscaleInstalador>(`${base}/instaladores`, { method: "POST", body: v });
}

// O download exige o token de login, então baixa por fetch e salva como arquivo.
export async function baixarTailscaleInstalador(id: string, so: SistemaOperacional): Promise<void> {
  const url = `${base}/instaladores/${encodeURIComponent(id)}${so === "deb" ? ".deb" : `?so=${so}`}`;
  const resp = await fetch((import.meta.env.VITE_API_BASE_URL?.trim() ?? "") + url, {
    headers: { Authorization: `Bearer ${getStoredAuthToken()}` },
  });
  if (!resp.ok) {
    throw new Error(resp.status === 404 ? "Link inválido ou expirado: gere outro instalador." : `Erro ao baixar (${resp.status})`);
  }
  const nome = /filename="([^"]+)"/.exec(resp.headers.get("content-disposition") ?? "")?.[1] ?? "instalador";
  const href = URL.createObjectURL(await resp.blob());
  const a = document.createElement("a");
  a.href = href;
  a.download = nome;
  a.click();
  URL.revokeObjectURL(href);
}
