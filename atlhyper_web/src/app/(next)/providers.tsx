"use client";

import { useEffect, useState } from "react";
import { QueryClientProvider } from "@tanstack/react-query";
import { Toaster } from "sonner";
import { I18nProvider, useI18n } from "@/i18n/context";
import { SessionLoader } from "@/components/session/SessionLoader";
import { createQueryClient } from "@/queries/client";
import { UiThemeProvider, useUiTheme } from "@/ui/theme";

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
      <SessionLoader />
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
