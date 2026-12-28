import { NavLink, Outlet } from "react-router";
import { CommandPalette } from "@/components/command-palette";
import { useTheme } from "@/components/theme-provider";
import { Button } from "@/components/ui/button";
import type { SessionUser } from "@/lib/session";

const navItems = [
  { to: "/", label: "值班台", end: true },
  { to: "/incidents", label: "故障" },
  { to: "/schedules", label: "排班" },
  { to: "/stats", label: "统计" },
  { to: "/settings", label: "设置" },
];

export function AppShell({ user }: { user: SessionUser | null }) {
  const { theme, toggleTheme } = useTheme();

  return (
    <div className="flex min-h-svh flex-col bg-background text-foreground md:flex-row">
      <aside className="flex shrink-0 flex-col bg-rail text-rail-foreground md:w-52">
        <div className="border-b border-sidebar-border px-4 py-4">
          <p className="text-sm font-semibold tracking-tight">Easy Oncall</p>
          <p className="mt-1 font-data text-xs text-rail-foreground/70">值班响应台</p>
        </div>
        <nav className="flex flex-wrap gap-1 p-3 md:flex-1 md:flex-col" aria-label="主导航">
          {navItems.map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              end={item.end}
              className={({ isActive }) =>
                `rounded-md px-3 py-2 text-sm ${isActive ? "bg-sidebar-accent text-sidebar-accent-foreground" : "text-rail-foreground/80 hover:bg-sidebar-accent/70"}`
              }
            >
              {item.label}
            </NavLink>
          ))}
        </nav>
      </aside>
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex items-center justify-between gap-3 border-b border-border bg-card px-4 py-3">
          <p className="text-sm text-muted-foreground">按 ⌘K 或 Ctrl+K 打开命令面板</p>
          <div className="ml-auto flex items-center gap-2">
            {user ? (
              <span className="text-sm">
                {user.display_name}
                <span className="ml-2 font-data text-xs text-muted-foreground">{user.role}</span>
              </span>
            ) : null}
            <Button type="button" variant="outline" onClick={toggleTheme}>
              {theme === "dark" ? "切换到浅色" : "切换到暗色"}
            </Button>
          </div>
        </header>
        <main className="flex-1 p-4 md:p-6">
          <Outlet />
        </main>
      </div>
      <CommandPalette />
    </div>
  );
}
