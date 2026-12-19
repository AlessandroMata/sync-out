import { apiRequest } from "../../lib/api-client";
import type { TribunalNome } from "../tribunais/api";

export type Evento = {
  id: number;
  tipo: string;
  saida: string;
  chave: string;
  tribunal?: TribunalNome;
  tribunais?: TribunalNome[];
  motivo: string;
  ip_antigo: string;
  ip_novo: string;
  quando: string;
};

// Newest first (the API lists ascending by id).
export async function listEventos(): Promise<Evento[]> {
  const data = await apiRequest<{ items: Evento[] }>("/api/v1/eventos?limite=1000");
  return [...data.items].reverse();
}
