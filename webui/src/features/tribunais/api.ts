import { ApiError, apiRequest } from "../../lib/api-client";
import { getStoredAuthToken } from "../auth/auth-store";

/** intervalo_s decimal (0,2 a 60; 0 = sem intervalo): 0.5 -> "0,5 s". */
export const INTERVALO_MIN = 0.2;
export const INTERVALO_MAX = 60;
export const fmtSegundos = (n: number): string => `${n.toLocaleString("pt-BR", { maximumFractionDigits: 1 })} s`;
export const intervaloInvalido = (n: number): boolean => Number.isNaN(n) || (n !== 0 && (n < INTERVALO_MIN || n > INTERVALO_MAX));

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

export type TribunalNome = { sigla: string; nome: string; uf: string; estado: string };

export type Tribunal = {
  ativo: boolean;
  chave: string;
  tribunal?: TribunalNome;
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
  origem: "manual" | "deploy" | "regra" | "central";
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
  tribunal?: TribunalNome;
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

export type CentralTribunal = {
  chave: string;
  rotulo: string;
  hosts: string[] | null;
  vagas_por_ip: number | null;
  teto_diario_por_ip: number | null;
  descanso_minutos: number | null;
  intervalo_s: number | null;
  tipos_aceitos: string[] | null;
  ativo: boolean | null;
  fonte: string;
  confianca: number | string | null;
  atualizado_em: string | number | null;
  atualizado_por: string;
  motivo: string;
  tribunal?: TribunalNome;
};

export type Divergencia = { chave: string; campo: string; sync_out: unknown; central: unknown };

export type CentralResp = {
  versao: string;
  recebido_em: string;
  ultimo_erro: string;
  divergencias: Divergencia[];
  so_no_central: string[];
  so_no_sync_out: string[];
  tribunais: CentralTribunal[];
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

export async function getCentral(): Promise<CentralResp> {
  const data = await apiRequest<CentralResp>(`${base}/central`);
  return {
    ...data,
    divergencias: data.divergencias ?? [],
    so_no_central: data.so_no_central ?? [],
    so_no_sync_out: data.so_no_sync_out ?? [],
    tribunais: data.tribunais ?? [],
  };
}

export function aplicarCentral(chave: string, motivo: string) {
  return apiRequest<unknown>(`${base}/${encodeURIComponent(chave)}/aplicar-central`, { method: "POST", body: { motivo } });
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
