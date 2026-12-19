import { apiRequest } from "../../lib/api-client";

export type Pool = {
  id: number;
  nome: string;
  descricao: string;
  cor: string;
  nodes: number;
  no_ar: number;
  caiu: number;
};

const base = "/api/v1/pools";

export async function listPools(): Promise<Pool[]> {
  const data = await apiRequest<{ items: Pool[] | null }>(base);
  return data.items ?? [];
}

export function createPool(body: { nome: string; descricao: string; cor: string }): Promise<Pool> {
  return apiRequest<Pool>(base, { method: "POST", body });
}

export function updatePool(nome: string, body: { descricao: string; cor: string }): Promise<Pool> {
  return apiRequest<Pool>(`${base}/${encodeURIComponent(nome)}`, { method: "PATCH", body });
}

export function deletePool(nome: string, forcar: boolean): Promise<void> {
  return apiRequest<void>(`${base}/${encodeURIComponent(nome)}${forcar ? "?forcar=1" : ""}`, { method: "DELETE" });
}

export function addPoolNodes(nome: string, hashes: string[]): Promise<{ alterados: number }> {
  return apiRequest(`${base}/${encodeURIComponent(nome)}/nodes`, { method: "POST", body: { hashes } });
}

export function removePoolNodes(nome: string, hashes: string[]): Promise<{ alterados: number }> {
  return apiRequest(`${base}/${encodeURIComponent(nome)}/nodes`, { method: "DELETE", body: { hashes } });
}
