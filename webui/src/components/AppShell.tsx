import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  AlertTriangle,
  Cable,
  Shield,
  ShieldBan,
  Database,
  LayoutDashboard,
  LogOut,
  Logs,
  Network,
  Regex,
  Rss,
  Server,
  Scale,
  Settings,
  Layers,
  Menu,
  X,
} from "lucide-react";
import { NavLink, Outlet, useNavigate } from "react-router-dom";
import { motion } from "framer-motion";
import { Button } from "./ui/Button";
import { cn } from "../lib/cn";
import { apiRequest } from "../lib/api-client";
import { useAuthStore } from "../features/auth/auth-store";
import { getEnvConfig } from "../features/systemConfig/api";
import { useI18n } from "../i18n";

type NavItem = {
  label: string;
  path: string;
  icon: typeof LayoutDashboard;
};

const navItems: NavItem[] = [
  { label: "Painel geral", path: "/dashboard", icon: LayoutDashboard },
  { label: "Plataformas", path: "/platforms", icon: Server },
  { label: "Listas de saídas", path: "/subscriptions", icon: Rss },
  { label: "Pool de saídas", path: "/nodes", icon: Network },
  { label: "Pools", path: "/pools", icon: Layers },
  { label: "Pontos de acesso", path: "/endpoints", icon: Cable },
  { label: "Máquinas Tailscale", path: "/tailscale", icon: Network },
  { label: "Firewall", path: "/firewall", icon: Shield },
  { label: "Tribunais", path: "/tribunais", icon: Scale },
  { label: "Eventos", path: "/eventos", icon: Logs },
  { label: "Blacklist", path: "/blacklist", icon: ShieldBan },
  { label: "Regras de cabeçalho", path: "/rules", icon: Regex },
  { label: "Logs de requisição", path: "/request-logs", icon: Logs },
  { label: "Recursos", path: "/resources", icon: Database },
  { label: "Configuração do sistema", path: "/system-config", icon: Settings },
];

type SystemInfoResponse = {
  version: string;
};

export function AppShell() {
  const { t } = useI18n();
  const clearToken = useAuthStore((state) => state.clearToken);
  const token = useAuthStore((state) => state.token);
  const navigate = useNavigate();
  const [menuOpen, setMenuOpen] = useState(false);

  // Cards no mobile: copia o texto do <th> para data-label de cada <td>.
  useEffect(() => {
    const main = document.querySelector(".main");
    if (!main) return;
    const label = () => {
      main.querySelectorAll("table.data-table").forEach((table) => {
        const heads = Array.from(table.querySelectorAll("thead th")).map((th) => th.textContent?.trim() ?? "");
        table.querySelectorAll("tbody tr").forEach((tr) => {
          Array.from(tr.children).forEach((td, i) => {
            if (heads[i] && td.getAttribute("data-label") !== heads[i]) td.setAttribute("data-label", heads[i]);
          });
        });
      });
    };
    label();
    const obs = new MutationObserver(label);
    obs.observe(main, { childList: true, subtree: true });
    return () => obs.disconnect();
  }, []);
  const envConfigQuery = useQuery({
    queryKey: ["system-config-env", "shell"],
    queryFn: getEnvConfig,
    staleTime: 30_000,
  });
  const systemInfoQuery = useQuery({
    queryKey: ["system-info", "shell"],
    queryFn: () => apiRequest<SystemInfoResponse>("/api/v1/system/info"),
    staleTime: 300_000,
  });
  const logoSrc = `${import.meta.env.BASE_URL}vite.svg`;
  const version = systemInfoQuery.data?.version?.trim();

  const envConfig = envConfigQuery.data;
  const authWarnings: string[] = [];
  if (envConfig && !envConfig.admin_token_set) {
    authWarnings.push(t("RESIN_ADMIN_TOKEN está vazio; a API do plano de controle não exige autenticação"));
  }
  if (envConfig && !envConfig.proxy_token_set) {
    authWarnings.push(t("RESIN_PROXY_TOKEN está vazio; o proxy direto/reverso não exige autenticação"));
  }
  if (envConfig && envConfig.admin_token_set && envConfig.admin_token_weak) {
    authWarnings.push(t("RESIN_ADMIN_TOKEN é fraco; use um token aleatório com mais entropia"));
  }
  if (envConfig && envConfig.proxy_token_set && envConfig.proxy_token_weak) {
    authWarnings.push(t("RESIN_PROXY_TOKEN é fraco; use um token aleatório com mais entropia"));
  }
  const showAuthWarning = authWarnings.length > 0;

  const logout = () => {
    clearToken();
    navigate("/login", { replace: true });
  };

  return (
    <div className="app-layout">
      <aside className={cn("sidebar", menuOpen && "sidebar-open")}>
        <div className="brand">
          <div className="brand-logo" aria-hidden="true">
            <img src={logoSrc} alt="Resin Logo" style={{ width: 20, height: 20 }} />
          </div>
          <div className="brand-copy">
            <div className="brand-title-row">
              <p className="brand-title">Resin</p>
              {version ? (
                <span className="brand-version" title={version} aria-label={`Version ${version}`}>
                  {version}
                </span>
              ) : null}
            </div>
            <p className="brand-subtitle">{t("Pool de proxies fixos de alta performance · Painel de administração")}</p>
          </div>
          <button
            type="button"
            className="nav-toggle"
            aria-label={t("Menu")}
            aria-expanded={menuOpen}
            onClick={() => setMenuOpen((v) => !v)}
          >
            {menuOpen ? <X size={20} /> : <Menu size={20} />}
          </button>
        </div>

        <div className="sidebar-main">
          <nav className="nav-list" aria-label={t("Navegação principal")} onClick={() => setMenuOpen(false)}>
            {navItems.map((item) => {
              const Icon = item.icon;
              return (
                <NavLink
                  key={item.path}
                  to={item.path}
                  className={({ isActive }) => cn("nav-item", isActive && "nav-item-active")}
                >
                  <Icon size={16} />
                  <span>{t(item.label)}</span>
                </NavLink>
              );
            })}
          </nav>
        </div>

        <div className="sidebar-bottom">
          {showAuthWarning ? (
            <div className="callout callout-warning sidebar-warning" role="alert">
              <AlertTriangle size={16} />
              <div className="sidebar-warning-copy">
                <strong>{t("Aviso de segurança")}</strong>
                <div className="sidebar-warning-list">
                  {authWarnings.map((warning) => (
                    <span key={warning}>{warning}</span>
                  ))}
                </div>
              </div>
            </div>
          ) : null}

          {!token ? <p className="sidebar-hint">{t("Em execução no modo sem autenticação")}</p> : null}

          <div className="sidebar-tools">
            {token ? (
              <Button
                variant="secondary"
                size="sm"
                className="sidebar-icon-btn"
                onClick={logout}
                aria-label={t("Sair")}
                title={t("Sair")}
              >
                <LogOut size={16} />
              </Button>
            ) : (
              <span className="sidebar-tool-spacer" aria-hidden="true" />
            )}
          </div>
        </div>
      </aside>

      <main className="main">
        <motion.div
          key="content"
          initial={{ opacity: 0, y: 8 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.24, ease: "easeOut" }}
          className="content"
        >
          <Outlet />
        </motion.div>
      </main>
    </div>
  );
}
