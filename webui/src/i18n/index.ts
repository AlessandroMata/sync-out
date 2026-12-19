import { useMemo } from "react";

// Painel só em pt-BR: t() apenas interpola {{var}}.
export function t(text: string, options?: Record<string, unknown>): string {
  if (!options) return text;
  return text.replace(/\{\{\s*(\w+)\s*\}\}/g, (m, k: string) => (k in options ? String(options[k]) : m));
}

export function useI18n() {
  return useMemo(() => ({ locale: "pt-BR" as const, t }), []);
}
