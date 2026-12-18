import { Languages } from "lucide-react";
import { cn } from "../lib/cn";
import { useI18n } from "../i18n";
import { SUPPORTED_LOCALES } from "../i18n/locale";

type LanguageSwitcherProps = {
  className?: string;
  compact?: boolean;
};

const LOCALE_SHORT_LABEL = { "zh-CN": "中", "en-US": "EN", "pt-BR": "PT" } as const;

export function LanguageSwitcher({ className, compact = false }: LanguageSwitcherProps) {
  const { locale, setLocale, t } = useI18n();

  if (compact) {
    const index = SUPPORTED_LOCALES.indexOf(locale);
    const nextLocale = SUPPORTED_LOCALES[(index + 1) % SUPPORTED_LOCALES.length];
    return (
      <button
        type="button"
        className={cn("locale-switch-compact", className)}
        onClick={() => setLocale(nextLocale)}
        aria-label={t("切换语言")}
        title={t("切换语言")}
      >
        <Languages size={14} />
        <span>{LOCALE_SHORT_LABEL[locale]}</span>
      </button>
    );
  }

  return (
    <div className={cn("locale-switch", className)} role="group" aria-label={t("切换语言")}>
      <button
        type="button"
        className={cn("locale-switch-btn", locale === "zh-CN" && "locale-switch-btn-active")}
        onClick={() => setLocale("zh-CN")}
        title={t("中文")}
      >
        {t("中文")}
      </button>
      <button
        type="button"
        className={cn("locale-switch-btn", locale === "en-US" && "locale-switch-btn-active")}
        onClick={() => setLocale("en-US")}
        title="English"
      >
        EN
      </button>
      <button
        type="button"
        className={cn("locale-switch-btn", locale === "pt-BR" && "locale-switch-btn-active")}
        onClick={() => setLocale("pt-BR")}
        title="Português (Brasil)"
      >
        PT
      </button>
    </div>
  );
}
