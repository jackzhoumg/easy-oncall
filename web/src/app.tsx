import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Navigate, Route, Routes, useLocation, useNavigate } from "react-router";
import { AppShell } from "@/components/app-shell";
import { ThemeProvider } from "@/components/theme-provider";
import { Button } from "@/components/ui/button";
import { TooltipProvider } from "@/components/ui/tooltip";
import { DeskPage } from "@/pages/desk";
import { IncidentDetailPage } from "@/pages/incident-detail";
import { IncidentsPage } from "@/pages/incidents";
import { IntegrationDetailPage } from "@/pages/integration-detail";
import { IntegrationsPage } from "@/pages/integrations";
import { LoginPage } from "@/pages/login";
import { MonitorsPage } from "@/pages/monitors";
import { PublicStatusPage } from "@/pages/public-status";
import { SchedulesPage } from "@/pages/schedules";
import { SettingsPage } from "@/pages/settings";
import { StatsPage } from "@/pages/stats";
import { LocaleProvider, useLocale } from "@/lib/i18n";
import { clearStoredUser, logoutRequest, probeSession, storeUser, type SessionUser } from "@/lib/session";

// 全局 React Query 客户端。retry: false 表示失败立刻交给页面展示，避免值班台在网络抖动时反复打接口。
const queryClient = new QueryClient({
  defaultOptions: {
    queries: { retry: false },
  },
});

/** 已登录后的路由表。AppShell 提供侧栏，子路由通过 Outlet 渲染到主内容区。 */
function AuthenticatedApp({
  user,
  onLogout,
}: {
  user: SessionUser | null;
  onLogout: () => Promise<void>;
}) {
  return (
    <Routes>
      <Route element={<AppShell user={user} onLogout={onLogout} />}>
        <Route index element={<DeskPage />} />
        <Route path="incidents" element={<IncidentsPage />} />
        <Route path="incidents/:id" element={<IncidentDetailPage />} />
        <Route path="monitors" element={<MonitorsPage />} />
        <Route path="schedules" element={<SchedulesPage />} />
        <Route path="integrations" element={<IntegrationsPage isAdmin={user?.role === "admin"} />} />
        <Route path="integrations/:id" element={<IntegrationDetailPage isAdmin={user?.role === "admin"} />} />
        <Route path="stats" element={<StatsPage />} />
        <Route path="settings" element={<SettingsPage user={user} />} />
        {/* 已登录还访问 /login，或访问未知路径，都回到值班台。 */}
        <Route path="login" element={<Navigate to="/" replace />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  );
}

/** 会话探测进行中的占位页，避免未确认登录状态时闪出登录表单或值班台。 */
function SessionProbeStatus() {
  const { t } = useLocale();
  return (
    <div className="flex min-h-svh items-center bg-background px-6 py-10">
      <p className="text-sm text-muted-foreground">{t("sessionChecking")}</p>
    </div>
  );
}

/** 会话探测失败（网络或 API 不可用）时的重试页。这和“未登录”不同：401 会走登录页。 */
function SessionProbeError({ onRetry }: { onRetry: () => void }) {
  const { t } = useLocale();
  return (
    <div className="flex min-h-svh flex-col items-start justify-center gap-4 bg-background px-6 py-10">
      <p className="text-sm text-foreground">{t("sessionError")}</p>
      <Button type="button" onClick={onRetry}>
        {t("retry")}
      </Button>
    </div>
  );
}

/**
 * 启动时做 session restore：用 Cookie 调 /api/v1/me，确认浏览器里是否还有有效会话。
 * 成功则写入 sessionStorage 并进入业务路由；401 视为未登录；网络失败则允许重试。
 */
function AppRoutes() {
  const location = useLocation();
  // 公开状态页不走登录门禁。单独拆组件，避免同一组件里条件调用 hooks。
  if (location.pathname.startsWith("/status/")) {
    return (
      <Routes>
        <Route path="/status/:slug" element={<PublicStatusPage />} />
      </Routes>
    );
  }
  return <AuthenticatedGate />;
}

function AuthenticatedGate() {
  const navigate = useNavigate();
  const [ready, setReady] = useState(false);
  const [authenticated, setAuthenticated] = useState(false);
  const [probeFailed, setProbeFailed] = useState(false);
  // 递增这个计数会重新跑探测 effect，对应错误页上的“重试”。
  const [probeAttempt, setProbeAttempt] = useState(0);
  const [user, setUser] = useState<SessionUser | null>(null);

  // session restore：页面刷新后 Cookie 可能还在，但 React 状态丢了，所以启动时再问一次 /me。
  useEffect(() => {
    // cancelled 防止组件卸载或重试后，旧请求晚到把新状态覆盖掉。
    let cancelled = false;
    setReady(false);
    setProbeFailed(false);
    probeSession()
      .then((nextUser) => {
        if (cancelled) return;
        if (nextUser) {
          storeUser(nextUser);
          setAuthenticated(true);
          setUser(nextUser);
        } else {
          clearStoredUser();
          setAuthenticated(false);
          setUser(null);
        }
        setReady(true);
      })
      .catch(() => {
        if (cancelled) return;
        setAuthenticated(false);
        setUser(null);
        setProbeFailed(true);
        setReady(true);
      });
    return () => {
      cancelled = true;
    };
  }, [probeAttempt]);

  if (!ready) {
    return <SessionProbeStatus />;
  }

  if (probeFailed) {
    return <SessionProbeError onRetry={() => setProbeAttempt((attempt) => attempt + 1)} />;
  }

  // 未登录只渲染登录页，不挂业务路由，避免未授权请求打到值班台接口。
  if (!authenticated) {
    return (
      <LoginPage
        onLoggedIn={(nextUser) => {
          storeUser(nextUser);
          setUser(nextUser);
          setAuthenticated(true);
          setReady(true);
          navigate("/");
        }}
      />
    );
  }

  return (
    <AuthenticatedApp
      user={user}
      onLogout={async () => {
        // 先让服务端作废 Cookie 会话，再清本地缓存和查询结果，避免退出后还能看到上一任的值班台。
        await logoutRequest();
        clearStoredUser();
        queryClient.clear();
        setAuthenticated(false);
        setUser(null);
        navigate("/");
      }}
    />
  );
}

/** 应用根组件：先提供 React Query 缓存，再套主题，最后做会话门禁。 */
export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <LocaleProvider>
          <TooltipProvider>
            <AppRoutes />
          </TooltipProvider>
        </LocaleProvider>
      </ThemeProvider>
    </QueryClientProvider>
  );
}
