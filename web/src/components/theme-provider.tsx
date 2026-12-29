import * as React from "react";

type Theme = "light" | "dark";

type ThemeProviderState = {
  theme: Theme;
  setTheme: (theme: Theme) => void;
  toggleTheme: () => void;
};

const STORAGE_KEY = "easy-oncall-theme";

// Context 默认 undefined，用来强制 useTheme 必须包在 ThemeProvider 里。
const ThemeProviderContext = React.createContext<ThemeProviderState | undefined>(undefined);

/** 从 localStorage 恢复主题。只有明确存了 dark 才用暗色，其它值都回落到浅色。 */
function readStoredTheme(): Theme {
  const stored = localStorage.getItem(STORAGE_KEY);
  return stored === "dark" ? "dark" : "light";
}

/** 把 light/dark 类名写到 <html> 上，Tailwind 的 dark: 变体靠这个类生效。 */
function applyTheme(theme: Theme) {
  const root = document.documentElement;
  root.classList.remove("light", "dark");
  root.classList.add(theme);
}

/**
 * 主题提供者。主题存在 localStorage，刷新后仍保持；这和登录会话用的 sessionStorage 不同。
 */
export function ThemeProvider({ children }: { children: React.ReactNode }) {
  // 用函数初始化，避免每次渲染都读 localStorage。
  const [theme, setThemeState] = React.useState<Theme>(() => readStoredTheme());

  React.useEffect(() => {
    applyTheme(theme);
    localStorage.setItem(STORAGE_KEY, theme);
  }, [theme]);

  const setTheme = React.useCallback((next: Theme) => {
    setThemeState(next);
  }, []);

  const toggleTheme = React.useCallback(() => {
    setThemeState((current) => (current === "dark" ? "light" : "dark"));
  }, []);

  // useMemo 保证 value 引用稳定，避免无关重渲染把所有 useTheme 消费者都刷新一遍。
  const value = React.useMemo(() => ({ theme, setTheme, toggleTheme }), [theme, setTheme, toggleTheme]);

  return <ThemeProviderContext.Provider value={value}>{children}</ThemeProviderContext.Provider>;
}

/** 读取当前主题。必须在 ThemeProvider 内部调用，否则抛错提醒接入位置不对。 */
export function useTheme() {
  const context = React.useContext(ThemeProviderContext);
  if (!context) {
    throw new Error("useTheme must be used within ThemeProvider");
  }
  return context;
}
