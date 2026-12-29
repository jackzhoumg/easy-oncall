import { Activity, BarChart3, CalendarClock, LayoutDashboard, LogOut, Search, Settings, Siren } from "lucide-react";
import { useEffect, useState } from "react";
import { NavLink, Outlet } from "react-router";
import { CommandPalette } from "@/components/command-palette";
import { useTheme } from "@/components/theme-provider";
import { Button } from "@/components/ui/button";
import type { SessionUser } from "@/lib/session";

// 主导航。值班台用 end: true，避免 /incidents 也被当成首页高亮。
const navItems = [
  { to: "/", label: "值班台", end: true, icon: LayoutDashboard },
  { to: "/incidents", label: "故障", icon: Siren },
  { to: "/monitors", label: "拨测", icon: Activity },
  { to: "/schedules", label: "排班", icon: CalendarClock },
  { to: "/stats", label: "统计", icon: BarChart3 },
  { to: "/settings", label: "设置", icon: Settings },
];

/** 顶栏时钟按 Asia/Shanghai 走，和故障时间、排班日界保持同一时区。 */
function shanghaiClock(now: Date) {
  return new Intl.DateTimeFormat("zh-CN", {
    timeZone: "Asia/Shanghai",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
  }).format(now);
}

/**
 * 登录后的应用外壳。侧栏只负责导航，顶栏负责搜索、上海时钟、当前操作人和主题。
 * 命令面板挂在壳层，任意业务页都能用 ⌘K / Ctrl+K 或点击搜索框打开。
 */
export function AppShell({
  user,
  onLogout,
}: {
  user: SessionUser | null;
  onLogout: () => Promise<void> | void;
}) {
  const { theme, toggleTheme } = useTheme();
  const [now, setNow] = useState(() => new Date());
  const [loggingOut, setLoggingOut] = useState(false);

  async function handleLogout() {
    if (loggingOut) return;
    setLoggingOut(true);
    try {
      await onLogout();
    } finally {
      setLoggingOut(false);
    }
  }

  // 顶栏时钟每秒刷新，值班交接时不用再看系统菜单栏。
  useEffect(() => {
    const timer = window.setInterval(() => setNow(new Date()), 1000);
    return () => window.clearInterval(timer);
  }, []);

  return (
    <div className="flex min-h-svh flex-col bg-transparent text-foreground md:flex-row">
      <aside className="flex shrink-0 flex-col border-b border-sidebar-border bg-rail text-rail-foreground md:w-56 md:border-r md:border-b-0">
        <div className="flex items-center gap-3 px-4 py-4">
          <span className="grid size-8 place-items-center rounded-lg bg-sidebar-primary text-xs font-semibold tracking-wide text-sidebar-primary-foreground shadow-[0_0_0_1px_rgba(61,190,165,0.35)]">
            EO
          </span>
          <div className="min-w-0">
            <p className="truncate text-sm font-semibold tracking-tight">Easy Oncall</p>
            <p className="text-[11px] text-rail-foreground/55">值班响应台</p>
          </div>
        </div>
        <nav className="flex flex-wrap gap-1 px-2.5 pb-3 md:flex-1 md:flex-col" aria-label="主导航">
          {navItems.map((item) => {
            const Icon = item.icon;
            return (
              <NavLink
                key={item.to}
                to={item.to}
                end={item.end}
                className={({ isActive }) =>
                  `flex items-center gap-2.5 rounded-lg px-2.5 py-2 text-sm transition-colors ${
                    isActive
                      ? "bg-sidebar-accent font-medium text-sidebar-accent-foreground shadow-[inset_0_0_0_1px_rgba(61,190,165,0.28)]"
                      : "text-rail-foreground/70 hover:bg-sidebar-accent/70 hover:text-rail-foreground"
                  }`
                }
              >
                <Icon className="size-4 shrink-0 opacity-85" aria-hidden="true" />
                {item.label}
              </NavLink>
            );
          })}
        </nav>
        <div className="mt-auto hidden border-t border-sidebar-border px-3 py-3 md:block">
          {user ? (
            <p className="truncate px-1 text-sm text-rail-foreground">{user.display_name}</p>
          ) : null}
          <button
            type="button"
            className="mt-2 flex w-full items-center gap-2 rounded-lg px-2 py-2 text-sm text-rail-foreground/70 hover:bg-sidebar-accent/70 hover:text-rail-foreground"
            onClick={() => void handleLogout()}
            disabled={loggingOut}
          >
            <LogOut className="size-4 shrink-0" aria-hidden="true" />
            {loggingOut ? "正在退出" : "退出登录"}
          </button>
          <p className="mt-2 px-1 font-data text-[11px] text-rail-foreground/40">Asia/Shanghai</p>
        </div>
      </aside>
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-14 items-center justify-between gap-3 border-b border-border/80 bg-card/80 px-4 backdrop-blur md:px-5">
          <button
            type="button"
            className="flex h-9 min-w-0 max-w-md flex-1 items-center gap-2 rounded-lg border border-border bg-background/70 px-3 text-left text-sm text-muted-foreground hover:border-signal/50 hover:text-foreground"
            onClick={() => window.dispatchEvent(new Event("easy-oncall-open-palette"))}
          >
            <Search className="size-3.5 shrink-0" aria-hidden="true" />
            <span className="truncate">按 ⌘K 或 Ctrl+K 打开命令面板</span>
          </button>
          <div className="ml-auto flex items-center gap-3">
            <p className="hidden font-data text-xs text-muted-foreground lg:block">{shanghaiClock(now)}</p>
            {user ? (
              <span className="hidden items-center gap-2 text-sm sm:inline-flex">
                <span className="grid size-7 place-items-center rounded-full bg-secondary text-[11px] font-medium">
                  {user.display_name.slice(0, 1).toUpperCase()}
                </span>
                <span className="leading-tight">
                  <span className="block">{user.display_name}</span>
                  <span className="block font-data text-[11px] text-muted-foreground">{user.role}</span>
                </span>
              </span>
            ) : null}
            <Button type="button" variant="outline" size="sm" onClick={toggleTheme}>
              {theme === "dark" ? "切换到浅色" : "切换到暗色"}
            </Button>
            <Button type="button" variant="outline" size="sm" onClick={() => void handleLogout()} disabled={loggingOut}>
              {loggingOut ? "正在退出" : "退出登录"}
            </Button>
          </div>
        </header>
        <main className="flex-1 px-4 py-4 md:px-5 md:py-5">
          <Outlet />
        </main>
      </div>
      <CommandPalette onLogout={() => void handleLogout()} />
    </div>
  );
}
