"use client";

/**
 * 新界面的深色 / 浅色。默认深色（设计定的是深色为主），选过的存在 localStorage。
 * 主题写在 <html data-theme>，令牌在 ui/styles/app.css 里按它切换；首次绘制前由 theme-boot.ts 的脚本先设好。
 */
import { createContext, useCallback, useContext, useEffect, useMemo, useSyncExternalStore, type ReactNode } from "react";
import { createLocalPreferenceStore } from "@/lib/local-preference-store";
import { UI_THEME_STORAGE_KEY } from "./theme-boot";

export type UiTheme = "dark" | "light";

export const uiThemeStore = createLocalPreferenceStore<UiTheme>({
  storageKey: UI_THEME_STORAGE_KEY,
  parse: (raw) => (raw === "light" ? "light" : "dark"),
  serverValue: "dark",
});

interface UiThemeContext {
  theme: UiTheme;
  setTheme: (theme: UiTheme) => void;
}

const Ctx = createContext<UiThemeContext | null>(null);

export function UiThemeProvider({ children }: { children: ReactNode }) {
  const theme = useSyncExternalStore(uiThemeStore.subscribe, uiThemeStore.getSnapshot, uiThemeStore.getServerSnapshot);
  useEffect(() => {
    document.documentElement.dataset.theme = theme;
  }, [theme]);
  const setTheme = useCallback((next: UiTheme) => uiThemeStore.set(next), []);
  const value = useMemo(() => ({ theme, setTheme }), [theme, setTheme]);
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function useUiTheme(): UiThemeContext {
  const ctx = useContext(Ctx);
  if (!ctx) throw new Error("useUiTheme must be used within UiThemeProvider");
  return ctx;
}
