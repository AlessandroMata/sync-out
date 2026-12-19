import { ApiError } from "./api-client";

type TranslateFn = (text: string, options?: Record<string, unknown>) => string;

const CODE_PT: Record<string, string> = {
  INVALID_ARGUMENT: "Argumento inválido",
  INTERNAL: "Erro interno",
  UNAVAILABLE: "Indisponível",
  UNAUTHORIZED: "Não autorizado",
  FORBIDDEN: "Acesso negado",
  NOT_FOUND: "Não encontrado",
  CONFLICT: "Conflito",
  PAYLOAD_TOO_LARGE: "Conteúdo grande demais",
  HTTP_ERROR: "Erro HTTP",
};

const CJK = /[\u3000-\u303f\u3400-\u9fff\uff00-\uffef]/;

export function formatApiErrorMessage(error: unknown, t: TranslateFn): string {
  if (error instanceof ApiError) {
    const label = CODE_PT[error.code] ?? error.code;
    // Mensagem em chinês (backend legado) nunca aparece: fica só o rótulo pt do código.
    if (!error.message || CJK.test(error.message)) return label || t("Erro desconhecido");
    return label ? `${label}: ${t(error.message)}` : t(error.message);
  }
  if (error instanceof Error) {
    return error.message && !CJK.test(error.message) ? t(error.message) : t("Erro desconhecido");
  }
  return t("Erro desconhecido");
}
