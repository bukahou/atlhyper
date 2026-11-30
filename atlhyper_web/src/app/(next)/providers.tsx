"use client";

import { useEffect, useState } from "react";
import { QueryClientProvider } from "@tanstack/react-query";
import { Toaster } from "sonner";
import { I18nProvider, useI18n } from "@/i18n/context";
import { useSessionBootstrap } from "@/hooks/useSessionBootstrap";
import { createQueryClient } from "@/queries/client";
import { UiThemeProvider, useUiTheme } from "@/ui/theme";

/** 会话级数据（权限、集群列表）；要在 QueryClientProvider 之内 */
function SessionBootstrap() {
  useSessionBootstrap();
  return null;
}

/** <html lang> 跟着界面语言走（新根布局里不写死） */
function HtmlLang() {
  const { language } = useI18n();
  useEffect(() => {
    document.documentElement.lang = language === "ja" ? "ja" : "zh-CN";
  }, [language]);
  return null;
}

function ThemedToaster() {
  const { theme } = useUiTheme();
  return <Toaster theme={theme} position="bottom-center" toastOptions={{ className: "ui-toast" }} />;
}

export function NextProviders({ children }: { children: React.ReactNode }) {
  const [queryClient] = useState(createQueryClient);
  return (
    <QueryClientProvider client={queryClient}>
      <SessionBootstrap />
      <UiThemeProvider>
        <I18nProvider>
          <HtmlLang />
          <ThemedToaster />
          {children}
        </I18nProvider>
      </UiThemeProvider>
    </QueryClientProvider>
  );
}
