import { ApiError, apiRequest } from "../../lib/api-client";
import { getStoredAuthToken } from "../auth/auth-store";

export type Limites = {
  vagas_por_ip: number;
  teto_diario_por_ip: number;
  descanso_minutos: number;
  intervalo_s: number;
};

export type StatusBloqueio = {
  saida: string;
  saida_tag: string;
  ip: string;
  ate: string;
  segundos_restantes: number;
  motivo: string;
};

export type Tribunal = {
  ativo: boolean;
  chave: string;
  rotulo: string;
  hosts: string[];
  limites: Limites;
  prioridade_max?: number;
  tipos_aceitos: string[];
  pools_aceitos: string[];
  saidas_elegiveis: number;
  ocupacao: { ativas: number; total: number };
  uso_diario: { saida: string; saida_tag: string; ip: string; usos: number }[];
  bloqueios: StatusBloqueio[];
  reservas: { conta: string; saida_tag: string; expira_em: string }[];
};

export type PatchTribunal = {
  chave?: string;
  rotulo?: string;
  hosts?: string[];
  vagas_por_ip?: number;
  teto_diario_por_ip?: number;
  descanso_minutos?: number;
  intervalo_s?: number;
  tipos_aceitos?: string[];
  pools_aceitos?: string[];
  ativo?: boolean;
  motivo: string;
};

export type Historico = {
  id: number;
  chave: string;
  campo: string;
  antes: string;
  depois: string;
  motivo: string;
  autor: string;
  origem: "manual" | "deploy" | "regra";
  quando: number;
};

export type EstatPonto = {
  hora: string;
  reservas: number;
  recusas: Record<string, number>;
  bloqueios: number;
  conexoes: number;
};

export type Estatisticas = {
  chave: string;
  janela: string;
  serie: EstatPonto[];
  totais: {
    reservas: number;
    recusas: Record<string, number>;
    recusas_total: number;
    bloqueios: number;
    conexoes: number;
  };
};

export type ConfigDiff = {
  adicionados: string[];
  removidos: string[];
  alterados: string[];
  padrao_alterado: boolean;
  aplicado: boolean;
};

export const TIPOS = ["vpn", "datacenter", "residencial", "isp"] as const;

const base = "/api/v1/tribunais";
const apiBase = (import.meta.env.VITE_API_BASE_URL?.trim() ?? "") as string;

/** Sync-contract errors are {codigo, mensagem}; surface them instead of the status text. */
export function tribunaisErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    const body = error.body as unknown as { codigo?: string; mensagem?: string } | null;
    if (body?.codigo) {
      return body.mensagem ? `${body.codigo}: ${body.mensagem}` : body.codigo;
    }
    return error.message;
  }
  return error instanceof Error ? error.message : String(error);
}

export async function listTribunais(): Promise<Tribunal[]> {
  const data = await apiRequest<Tribunal[]>(base);
  return (Array.isArray(data) ? data : []).map((t) => ({
    ...t,
    hosts: t.hosts ?? [],
    tipos_aceitos: t.tipos_aceitos ?? [],
    pools_aceitos: t.pools_aceitos ?? [],
    bloqueios: t.bloqueios ?? [],
  }));
}

export function patchTribunal(chave: string, body: PatchTribunal) {
  return apiRequest<unknown>(`${base}/${encodeURIComponent(chave)}`, { method: "PATCH", body });
}

export function createTribunal(body: PatchTribunal & { chave: string }) {
  return apiRequest<unknown>(base, { method: "POST", body });
}

export function deleteTribunal(chave: string, motivo: string) {
  return apiRequest<void>(`${base}/${encodeURIComponent(chave)}?motivo=${encodeURIComponent(motivo)}`, { method: "DELETE" });
}

export async function getHistorico(chave: string): Promise<Historico[]> {
  const data = await apiRequest<{ items: Historico[] }>(`${base}/${encodeURIComponent(chave)}/historico?limite=100`);
  return Array.isArray(data.items) ? data.items : [];
}

export function getEstatisticas(chave: string, janela: "24h" | "7d") {
  return apiRequest<Estatisticas>(`${base}/${encodeURIComponent(chave)}/estatisticas?janela=${janela}`);
}

export function unblock(saida: string, chave: string) {
  return apiRequest<void>(`/api/v1/bloqueios/${encodeURIComponent(saida)}/${encodeURIComponent(chave)}`, { method: "DELETE" });
}

async function rawYaml(path: string, init: RequestInit): Promise<Response> {
  const headers = new Headers(init.headers);
  const token = getStoredAuthToken();
  if (token) {
    headers.set("Authorization", `Bearer ${token}`);
  }
  const response = await fetch(`${apiBase}${path}`, { ...init, headers });
  if (!response.ok) {
    let message = response.statusText;
    try {
      const body = (await response.json()) as { codigo?: string; mensagem?: string };
      message = body.codigo ? `${body.codigo}: ${body.mensagem ?? ""}` : message;
    } catch {
      /* not json */
    }
    throw new Error(message);
  }
  return response;
}

export async function getConfigYaml(): Promise<string> {
  return (await rawYaml(`${base}/config`, {})).text();
}

export async function putConfigYaml(yaml: string, dryRun: boolean): Promise<ConfigDiff> {
  const response = await rawYaml(`${base}/config${dryRun ? "?dry_run=1" : ""}`, {
    method: "PUT",
    headers: { "Content-Type": "application/yaml" },
    body: yaml,
  });
  return (await response.json()) as ConfigDiff;
}
