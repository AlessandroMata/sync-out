export type AppLocale = "zh-CN" | "en-US" | "pt-BR";

export const STORAGE_KEY = "resin.webui.locale";
export const DEFAULT_LOCALE: AppLocale = "zh-CN";
export const SUPPORTED_LOCALES: readonly AppLocale[] = ["zh-CN", "en-US", "pt-BR"];

let currentLocale: AppLocale = DEFAULT_LOCALE;

export function isLocale(value: unknown): value is AppLocale {
  return value === "zh-CN" || value === "en-US" || value === "pt-BR";
}

export function normalizeLocale(value: string | null | undefined): AppLocale {
  if (value && isLocale(value)) {
    return value;
  }
  const lower = value?.toLowerCase() ?? "";
  if (lower.startsWith("zh")) {
    return "zh-CN";
  }
  if (lower.startsWith("pt")) {
    return "pt-BR";
  }
  return "en-US";
}

export function detectInitialLocale(): AppLocale {
  if (typeof window === "undefined") {
    return DEFAULT_LOCALE;
  }

  const stored = window.localStorage.getItem(STORAGE_KEY);
  if (isLocale(stored)) {
    return stored;
  }

  return normalizeLocale(window.navigator.language);
}

export function persistLocale(locale: AppLocale) {
  if (typeof window === "undefined") {
    return;
  }
  window.localStorage.setItem(STORAGE_KEY, locale);
}

export function getCurrentLocale(): AppLocale {
  return currentLocale;
}

export function setCurrentLocale(locale: AppLocale) {
  currentLocale = locale;
}
