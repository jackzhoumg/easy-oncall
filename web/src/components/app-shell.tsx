import { NavLink, Outlet } from "react-router";
import { CommandPalette } from "@/components/command-palette";
import { useTheme } from "@/components/theme-provider";
import { Button } from "@/components/ui/button";
import type { SessionUser } from "@/lib/session";

// 主导航。值班台用 end: true，避免 /incidents 也被当成首页高亮。
const navItems = [
  { to: "/", label: "值班台", end: true },
  { to: "/incidents", label: "故障" },
  { to: "/monitors", label: "拨测" },
  { to: "/schedules", label: "排班" },
  { to: "/stats", label: "统计" },
  { to: "/settings", label: "设置" },
];

/**
 * 登录后的应用外壳：左侧导航、顶部用户信息、主内容 Outlet，以及全局命令面板。
 * 命令面板挂在壳层，这样任意业务页都能用 ⌘K / Ctrl+K 跳转。
 */
export function AppShell({ user }: { user: SessionUser | null }) {
  const { theme, toggleTheme } = useTheme();

  return (
    <div className="flex min-h-svh flex-col bg-background text-foreground md:flex-row">
      {/* 左侧导航：小屏改成顶部横排，避免值班时侧栏占掉列表宽度。 */}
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
        {/* 顶栏：提示命令面板快捷键，并展示当前用户和角色。 */}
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
        {/* 子路由页面渲染在这里，壳层本身不关心当前是值班台还是设置。 */}
        <main className="flex-1 p-4 md:p-6">
          <Outlet />
        </main>
      </div>
      {/* 命令面板挂在壳层，任意业务页都能 ⌘K / Ctrl+K 搜故障或跳转。 */}
      <CommandPalette />
    </div>
  );
}
