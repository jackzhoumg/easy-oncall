import { Activity, BarChart3, CalendarClock, LayoutDashboard, LogOut, Moon, Search, Settings, Siren, Sun } from "lucide-react";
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
    hour12: false,
  }).format(now);
}

/**
 * 登录后的应用外壳。侧栏只负责导航，顶栏负责搜索、当前操作人和退出。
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

  // 顶栏时钟每分钟刷新即可，秒级跳动会抢值班台上的注意力。
  useEffect(() => {
    const timer = window.setInterval(() => setNow(new Date()), 30_000);
    return () => window.clearInterval(timer);
  }, []);

  return (
    <div className="flex min-h-svh flex-col bg-background text-foreground md:flex-row">
      <aside className="flex shrink-0 flex-col border-b border-sidebar-border bg-rail text-rail-foreground md:w-52 md:border-r md:border-b-0">
        <div className="px-4 py-5">
          <p className="text-sm font-semibold tracking-tight">Easy Oncall</p>
        </div>
        <nav className="flex flex-wrap gap-0.5 px-2 pb-3 md:flex-1 md:flex-col" aria-label="主导航">
          {navItems.map((item) => {
            const Icon = item.icon;
            return (
              <NavLink
                key={item.to}
                to={item.to}
                end={item.end}
                className={({ isActive }) =>
                  `flex items-center gap-2.5 rounded-md px-2.5 py-2 text-sm transition-colors ${
                    isActive
                      ? "bg-sidebar-accent font-medium text-sidebar-accent-foreground"
                      : "text-rail-foreground/65 hover:bg-sidebar-accent/60 hover:text-rail-foreground"
                  }`
                }
              >
                <Icon className="size-4 shrink-0 opacity-80" aria-hidden="true" />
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
            className="flex h-8 min-w-0 max-w-sm flex-1 items-center gap-2 rounded-md px-2 text-left text-sm text-muted-foreground hover:bg-muted hover:text-foreground"
            onClick={() => window.dispatchEvent(new Event("easy-oncall-open-palette"))}
          >
            <Search className="size-3.5 shrink-0" aria-hidden="true" />
            <span className="truncate">搜索</span>
            <span className="ml-auto hidden font-data text-[11px] text-muted-foreground/80 sm:inline">⌘K</span>
          </button>
          <div className="ml-auto flex items-center gap-1.5">
            <p className="hidden px-2 font-data text-xs text-muted-foreground lg:block">{shanghaiClock(now)}</p>
            {user ? (
              <span className="hidden px-2 text-sm text-muted-foreground sm:inline">
                {user.display_name}
              </span>
            ) : null}
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              onClick={toggleTheme}
              aria-label={theme === "dark" ? "切换到浅色" : "切换到暗色"}
            >
              {theme === "dark" ? <Sun className="size-4" /> : <Moon className="size-4" />}
            </Button>
            <Button type="button" variant="ghost" size="sm" onClick={() => void handleLogout()} disabled={loggingOut}>
              <LogOut className="size-3.5" aria-hidden="true" />
              {loggingOut ? "正在退出" : "退出登录"}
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
