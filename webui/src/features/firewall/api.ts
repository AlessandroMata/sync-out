import { apiRequest } from "../../lib/api-client";

export type DestAction = "pool" | "direto" | "bloquear";

export type DestRule = {
  id: string;
  ordem: number;
  destino: string;
  portas: number[];
  acao: DestAction;
  descricao: string;
  acertos?: number;
};

export type DestRulesResponse = {
  acao_padrao: DestAction;
  regras: DestRule[];
};

export type RecentBlock = {
  host: string;
  porta: number;
  origem: string;
  hora: string;
  regra_id?: string;
};

const basePath = "/api/v1/regras-destino";

function normalize(raw: DestRulesResponse): DestRulesResponse {
  return {
    acao_padrao: raw.acao_padrao || "pool",
    regras: (Array.isArray(raw.regras) ? raw.regras : []).map((rule) => ({
      ...rule,
      portas: Array.isArray(rule.portas) ? rule.portas : [],
      descricao: rule.descricao || "",
      acertos: Number(rule.acertos) || 0,
    })),
  };
}

export async function getDestRules(): Promise<DestRulesResponse> {
  return normalize(await apiRequest<DestRulesResponse>(basePath));
}

export async function putDestRules(input: DestRulesResponse): Promise<DestRulesResponse> {
  const body = {
    acao_padrao: input.acao_padrao,
    regras: input.regras.map(({ acertos: _hits, ...rule }) => rule),
  };
  return normalize(await apiRequest<DestRulesResponse>(basePath, { method: "PUT", body }));
}

export async function listRecentBlocks(): Promise<RecentBlock[]> {
  const data = await apiRequest<{ items: RecentBlock[] }>(`${basePath}/bloqueios-recentes`);
  return Array.isArray(data.items) ? data.items : [];
}
