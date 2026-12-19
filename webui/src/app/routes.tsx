import { Navigate, Route, Routes, useLocation } from "react-router-dom";
import { AppShell } from "../components/AppShell";
import { LoginPage } from "../features/auth/LoginPage";
import { DashboardPage } from "../features/dashboard/DashboardPage";
import { EndpointsPage } from "../features/endpoints/EndpointsPage";
import { TailscalePage } from "../features/tailscale/TailscalePage";
import { EventosPage } from "../features/eventos/EventosPage";
import { BlacklistPage } from "../features/blacklist/BlacklistPage";
import { FirewallPage } from "../features/firewall/FirewallPage";
import { PoolsPage } from "../features/pools/PoolsPage";
import { TribunaisPage } from "../features/tribunais/TribunaisPage";
import { GeoIPPage } from "../features/geoip/GeoIPPage";
import { NodesPage } from "../features/nodes/NodesPage";
import { RequireAuth } from "../features/auth/RequireAuth";
import { PlatformDetailPage } from "../features/platforms/PlatformDetailPage";
import { PlatformPage } from "../features/platforms/PlatformPage";
import { RequestLogsPage } from "../features/requestLogs/RequestLogsPage";
import { RulesPage } from "../features/rules/RulesPage";
import { SubscriptionPage } from "../features/subscriptions/SubscriptionPage";
import { SystemConfigPage } from "../features/systemConfig/SystemConfigPage";

function NodesRoute() {
  const location = useLocation();
  return <NodesPage key={location.search} />;
}

export function AppRoutes() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />

      <Route
        element={
          <RequireAuth>
            <AppShell />
          </RequireAuth>
        }
      >
        <Route path="/" element={<Navigate to="/dashboard" replace />} />
        <Route path="/dashboard" element={<DashboardPage />} />
        <Route path="/platforms" element={<PlatformPage />} />
        <Route path="/platforms/:platformId" element={<PlatformDetailPage />} />
        <Route path="/subscriptions" element={<SubscriptionPage />} />
        <Route path="/nodes" element={<NodesRoute />} />
        <Route path="/endpoints" element={<EndpointsPage />} />
        <Route path="/tailscale" element={<TailscalePage />} />
        <Route path="/firewall" element={<FirewallPage />} />
        <Route path="/pools" element={<PoolsPage />} />
        <Route path="/tribunais" element={<TribunaisPage />} />
        <Route path="/eventos" element={<EventosPage />} />
        <Route path="/blacklist" element={<BlacklistPage />} />
        <Route path="/rules" element={<RulesPage />} />
        <Route path="/request-logs" element={<RequestLogsPage />} />
        <Route path="/resources" element={<GeoIPPage />} />
        <Route path="/system-config" element={<SystemConfigPage />} />
      </Route>

      <Route path="*" element={<Navigate to="/dashboard" replace />} />
    </Routes>
  );
}
