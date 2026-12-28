import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Navigate, Route, Routes, useNavigate } from "react-router";
import { AppShell } from "@/components/app-shell";
import { ThemeProvider } from "@/components/theme-provider";
import { DeskPage } from "@/pages/desk";
import { IncidentsPage } from "@/pages/incidents";
import { LoginPage } from "@/pages/login";
import { SchedulesPage } from "@/pages/schedules";
import { SettingsPage } from "@/pages/settings";
import { StatsPage } from "@/pages/stats";
import { clearStoredUser, probeSession, storeUser, type SessionUser } from "@/lib/session";

const queryClient = new QueryClient({
  defaultOptions: {
    queries: { retry: false },
  },
});

function AuthenticatedApp({
  user,
}: {
  user: SessionUser | null;
}) {
  return (
    <Routes>
      <Route element={<AppShell user={user} />}>
        <Route index element={<DeskPage />} />
        <Route path="incidents" element={<IncidentsPage />} />
        <Route path="schedules" element={<SchedulesPage />} />
        <Route path="stats" element={<StatsPage />} />
        <Route path="settings" element={<SettingsPage user={user} />} />
        <Route path="login" element={<Navigate to="/" replace />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  );
}

function SessionProbeStatus() {
  return (
    <div className="flex min-h-svh items-center bg-background px-6 py-10">
      <p className="text-sm text-muted-foreground">正在确认登录状态</p>
    </div>
  );
}

function AppRoutes() {
  const navigate = useNavigate();
  const [ready, setReady] = useState(false);
  const [authenticated, setAuthenticated] = useState(false);
  const [user, setUser] = useState<SessionUser | null>(null);

  useEffect(() => {
    let cancelled = false;
    probeSession().then((nextUser) => {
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
    });
    return () => {
      cancelled = true;
    };
  }, []);

  if (!ready) {
    return <SessionProbeStatus />;
  }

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

  return <AuthenticatedApp user={user} />;
}

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <AppRoutes />
      </ThemeProvider>
    </QueryClientProvider>
  );
}
