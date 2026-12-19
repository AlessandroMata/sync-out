import { apiRequest } from "../../lib/api-client";
import type { TribunalNome } from "../tribunais/api";

export type BlacklistItem = {
  id: number;
  ip: string;
  saida: string;
  saida_tag: string;
  tipo: string;
  chave: string;
  tribunal?: TribunalNome;
  rotulo: string;
  motivo: string;
  evidencia: string;
  origem: string;
  inicio: string;
  fim: string;
  segundos_restantes: number;
  vezes_7d: number;
};

export type BlacklistResumo = {
  ips_barrados: number;
  tribunais: number;
  chaves_sem_saida: string[];
};

export type BlacklistResponse = {
  items: BlacklistItem[];
  resumo: BlacklistResumo;
};

const basePath = "/api/v1/blacklist";

export async function getBlacklist(): Promise<BlacklistResponse> {
  const raw = await apiRequest<BlacklistResponse>(basePath);
  return {
    items: Array.isArray(raw.items) ? raw.items : [],
    resumo: {
      ips_barrados: raw.resumo?.ips_barrados ?? 0,
      tribunais: raw.resumo?.tribunais ?? 0,
      chaves_sem_saida: Array.isArray(raw.resumo?.chaves_sem_saida) ? raw.resumo.chaves_sem_saida : [],
    },
  };
}

export async function liberarBloqueio(id: number, motivo: string): Promise<void> {
  await apiRequest<void>(`${basePath}/${id}/liberar`, { method: "POST", body: { motivo } });
}
