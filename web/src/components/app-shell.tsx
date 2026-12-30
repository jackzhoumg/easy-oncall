import { Activity, BarChart3, CalendarClock, LayoutDashboard, LogOut, Moon, Plug, Search, Settings, Siren, Sun } from "lucide-react";
import { useEffect, useState } from "react";
import { NavLink, Outlet } from "react-router";
import { CommandPalette } from "@/components/command-palette";
import { useTheme } from "@/components/theme-provider";
import { Button } from "@/components/ui/button";
import { LocaleSwitch, useLocale } from "@/lib/i18n";
import type { SessionUser } from "@/lib/session";

function shanghaiClock(now: Date, locale: string) {
  return new Intl.DateTimeFormat(locale === "en" ? "en-GB" : "zh-CN", {
    timeZone: "Asia/Shanghai",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  }).format(now);
}

function initials(name: string) {
  return name.trim().slice(0, 1) || "·";
}

export function AppShell({
  user,
  onLogout,
}: {
  user: SessionUser | null;
  onLogout: () => Promise<void> | void;
}) {
  const { theme, toggleTheme } = useTheme();
  const { locale, t } = useLocale();
  const [now, setNow] = useState(() => new Date());
  const [loggingOut, setLoggingOut] = useState(false);
  const navItems = [
    { to: "/", label: t("navDesk"), end: true, icon: LayoutDashboard },
    { to: "/incidents", label: t("navIncidents"), icon: Siren },
    { to: "/monitors", label: t("navMonitors"), icon: Activity },
    { to: "/schedules", label: t("navSchedules"), icon: CalendarClock },
    { to: "/integrations", label: t("navIntegrations"), icon: Plug },
    { to: "/stats", label: t("navStats"), icon: BarChart3 },
    { to: "/settings", label: t("navSettings"), icon: Settings },
  ];

  async function handleLogout() {
    if (loggingOut) return;
    setLoggingOut(true);
    try {
      await onLogout();
    } finally {
      setLoggingOut(false);
    }
  }

  useEffect(() => {
    const timer = window.setInterval(() => setNow(new Date()), 30_000);
    return () => window.clearInterval(timer);
  }, []);

  return (
    <div className="flex min-h-svh flex-col bg-background text-foreground md:flex-row">
      <aside className="flex shrink-0 flex-col border-b border-border bg-rail text-rail-foreground md:w-52 md:border-r md:border-b-0">
        <div className="px-4 py-5">
          <p className="text-[13px] font-medium tracking-tight text-foreground">{t("brand")}</p>
        </div>
        <nav className="flex flex-wrap gap-0.5 px-2 pb-3 md:flex-1 md:flex-col" aria-label={t("navMain")}>
          {navItems.map((item) => {
            const Icon = item.icon;
            return (
              <NavLink
                key={item.to}
                to={item.to}
                end={item.end}
                className={({ isActive }) =>
                  `flex items-center gap-2.5 rounded-md px-2.5 py-1.5 text-[13px] transition-colors ${
                    isActive
                      ? "bg-white/[0.06] font-medium text-foreground"
                      : "text-muted-foreground hover:bg-white/[0.04] hover:text-foreground"
                  }`
                }
              >
                <Icon className="size-4 shrink-0 opacity-70" aria-hidden="true" />
                {item.label}
              </NavLink>
            );
          })}
        </nav>
      </aside>
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-12 items-center justify-between gap-3 border-b border-border px-4 md:px-6">
          <button
            type="button"
            className="flex h-8 min-w-0 max-w-sm flex-1 items-center gap-2 rounded-md border border-border px-2.5 text-left text-[13px] text-muted-foreground hover:border-white/15 hover:text-foreground"
            onClick={() => window.dispatchEvent(new Event("easy-oncall-open-palette"))}
          >
            <Search className="size-3.5 shrink-0" aria-hidden="true" />
            <span className="truncate">{t("search")}</span>
            <span className="ml-auto hidden font-data text-[11px] text-muted-foreground/80 sm:inline">⌘K</span>
          </button>
          <div className="ml-auto flex items-center gap-1">
            <p className="hidden px-2 font-data text-xs tabular-nums text-muted-foreground lg:block">{shanghaiClock(now, locale)}</p>
            <LocaleSwitch />
            {user ? (
              <span
                className="mr-1 hidden size-7 items-center justify-center rounded-full bg-muted text-[11px] font-medium text-foreground sm:inline-flex"
                title={user.display_name}
              >
                {initials(user.display_name)}
              </span>
            ) : null}
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              onClick={toggleTheme}
              aria-label={theme === "dark" ? t("themeToLight") : t("themeToDark")}
              title={theme === "dark" ? t("themeToLight") : t("themeToDark")}
            >
              {theme === "dark" ? <Sun className="size-4" /> : <Moon className="size-4" />}
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              onClick={() => void handleLogout()}
              disabled={loggingOut}
              aria-label={loggingOut ? t("loggingOut") : t("logout")}
              title={loggingOut ? t("loggingOut") : t("logout")}
            >
              <LogOut className="size-3.5" aria-hidden="true" />
            </Button>
          </div>
        </header>
        <main className="flex-1 px-4 py-5 md:px-6 md:py-6">
          <Outlet />
        </main>
      </div>
      <CommandPalette onLogout={() => void handleLogout()} />
    </div>
  );
}
