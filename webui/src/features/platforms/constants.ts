import type {
  PlatformAllocationPolicy,
  PlatformEmptyAccountBehavior,
  PlatformMissAction,
} from "./types";

export const allocationPolicies: PlatformAllocationPolicy[] = [
  "BALANCED",
  "PREFER_LOW_LATENCY",
  "PREFER_IDLE_IP",
];

export const missActions: PlatformMissAction[] = ["TREAT_AS_EMPTY", "REJECT"];

export const emptyAccountBehaviors: PlatformEmptyAccountBehavior[] = [
  "RANDOM",
  "FIXED_HEADER",
  "ACCOUNT_HEADER_RULE",
];

export const allocationPolicyLabel: Record<PlatformAllocationPolicy, string> = {
  BALANCED: "Equilibrado",
  PREFER_LOW_LATENCY: "Priorizar baixa latência",
  PREFER_IDLE_IP: "Priorizar IP de saída ocioso",
};

export const missActionLabel: Record<PlatformMissAction, string> = {
  TREAT_AS_EMPTY: "Tratar como conta vazia",
  REJECT: "Rejeitar requisições de proxy",
};

export const emptyAccountBehaviorLabel: Record<PlatformEmptyAccountBehavior, string> = {
  RANDOM: "Rotear aleatoriamente",
  FIXED_HEADER: "Extrair cabeçalhos especificados como Conta",
  ACCOUNT_HEADER_RULE: "Extrair Conta pelas regras globais de cabeçalho",
};
