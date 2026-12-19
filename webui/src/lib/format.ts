export const EMPTY = "—";

/** IP válido (v4/v6) ou "—"; texto de erro/vazio nunca aparece. */
export function cleanIP(value: string | null | undefined): string {
  const v = (value ?? "").trim();
  return /^[0-9a-fA-F:.]+$/.test(v) && /[.:]/.test(v) ? v : EMPTY;
}
