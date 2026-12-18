import { apiRequest } from "../../lib/api-client";

export type TailscaleMachine = {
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
