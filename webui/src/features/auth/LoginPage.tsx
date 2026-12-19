import { zodResolver } from "@hookform/resolvers/zod";
import { Eye, EyeOff, Info, ShieldCheck } from "lucide-react";
import { useEffect, useState } from "react";
import { useForm } from "react-hook-form";
import { useLocation, useNavigate } from "react-router-dom";
import { z } from "zod";
import { Card } from "../../components/ui/Card";
import { Input } from "../../components/ui/Input";
import { Button } from "../../components/ui/Button";
import { useAuthStore } from "./auth-store";
import { apiRequest, ApiError } from "../../lib/api-client";
import { useI18n } from "../../i18n";

const formSchema = z.object({
  token: z.string().trim().min(1, "Informe o Admin Token"),
});

type LoginFormInput = z.infer<typeof formSchema>;

export function LoginPage() {
  const { t } = useI18n();
  const navigate = useNavigate();
  const location = useLocation();
  const setToken = useAuthStore((state) => state.setToken);
  const storedToken = useAuthStore((state) => state.token);
  const [submitError, setSubmitError] = useState("");
  const [isPasswordVisible, setIsPasswordVisible] = useState(false);

  const {
    register,
    handleSubmit,
    formState: { errors, isSubmitting },
  } = useForm<LoginFormInput>({
    resolver: zodResolver(formSchema),
    defaultValues: { token: "" },
  });

  useEffect(() => {
    const params = new URLSearchParams(location.search);
    const next = params.get("next") || "/platforms";

    if (storedToken) {
      navigate(next, { replace: true });
      return;
    }

    let active = true;
    const controller = new AbortController();

    const checkAuthMode = async () => {
      try {
        const response = await fetch("/api/v1/system/info", {
          method: "GET",
          signal: controller.signal,
        });
        if (!active) {
          return;
        }
        if (response.ok) {
          navigate(next, { replace: true });
        }
      } catch {
        // Keep login page for secured deployments or temporary network errors.
      }
    };
    void checkAuthMode();

    return () => {
      active = false;
      controller.abort();
    };
  }, [location.search, navigate, storedToken]);

  const onSubmit = handleSubmit(async (values) => {
    setSubmitError("");

    try {
      await apiRequest("/api/v1/system/info", {
        auth: true,
        token: values.token,
      });
    } catch (error) {
      if (error instanceof ApiError) {
        setSubmitError(t("Falha no login: {{message}}", { message: error.message }));
      } else {
        setSubmitError(t("Falha no login: não foi possível conectar à API. Verifique se o Resin está rodando na porta 2260 e se o frontend foi iniciado com `npm run dev` (com o proxy /api)."));
      }
      return;
    }

    setToken(values.token);

    const params = new URLSearchParams(location.search);
    const next = params.get("next") || "/platforms";
    navigate(next, { replace: true });
  });

  return (
    <main className="login-layout">
      <Card className="login-card">
        <div className="login-header">
          <div className="brand-logo" aria-hidden="true">
            <ShieldCheck size={18} />
          </div>
          <div className="login-heading-copy">
            <h1 className="login-title">{t("Login do administrador")}</h1>
          </div>
        </div>

        <form className="login-form" onSubmit={onSubmit}>
          <label className="field-label field-label-with-info login-token-label" htmlFor="token">
            <span>{t("Token de administrador")}</span>
            <span
              className="subscription-info-icon"
              title={t("O token de administrador é configurado pela variável de ambiente `RESIN_ADMIN_TOKEN`")}
              aria-label={t("O token de administrador é configurado pela variável de ambiente `RESIN_ADMIN_TOKEN`")}
              tabIndex={0}
            >
              <Info size={14} />
            </span>
          </label>
          <div className="login-input-wrap">
            <Input
              id="token"
              className="login-token-input"
              autoComplete="off"
              type={isPasswordVisible ? "text" : "password"}
              invalid={Boolean(errors.token)}
              {...register("token")}
            />
            <Button
              variant="ghost"
              size="sm"
              className="password-visibility-toggle"
              aria-label={isPasswordVisible ? t("Ocultar token de administrador") : t("Mostrar token de administrador")}
              title={isPasswordVisible ? t("Ocultar token de administrador") : t("Mostrar token de administrador")}
              onClick={() => setIsPasswordVisible((visible) => !visible)}
            >
              {isPasswordVisible ? <EyeOff size={16} /> : <Eye size={16} />}
            </Button>
          </div>

          {errors.token?.message ? <p className="field-error">{t(errors.token.message)}</p> : null}
          {submitError ? <p className="field-error">{submitError}</p> : null}

          <Button type="submit" className="w-full login-submit" disabled={isSubmitting}>
            {isSubmitting ? t("Validando...") : t("Entrar no painel")}
          </Button>
        </form>
      </Card>
    </main>
  );
}
