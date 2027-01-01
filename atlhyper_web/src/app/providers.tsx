"use client";

import { useCallback, useEffect, useState } from "react";
import { usePathname, useRouter } from "next/navigation";
import { QueryClientProvider } from "@tanstack/react-query";
import { Toaster, toast } from "sonner";
import { useFullTextOnHover } from "@/ui/hooks/useFullTextOnHover";
import { useSessionExpiry } from "@/hooks/useSessionExpiry";
import { paths } from "@/lib/paths";
import { I18nProvider, useI18n } from "@/i18n/context";
import { HTML_LANG } from "@/i18n/language-preference";
import { ROOT_TEXTS } from "@/i18n/locales/root-texts";
import { usePatientNavigation } from "@/hooks/usePatientNavigation";
import { useSessionBootstrap } from "@/hooks/useSessionBootstrap";
import { useUnreadableRecovery } from "@/hooks/useUnreadableRecovery";
import { createQueryClient } from "@/queries/client";
import { useAuthStore } from "@/store/authStore";
import { UiThemeProvider, useUiTheme } from "@/ui/theme";

/** 会话级数据（权限、集群列表）；要在 QueryClientProvider 之内 */
function SessionBootstrap() {
  useSessionBootstrap();
  return null;
}

/** <html lang> 与网页描述跟着界面语言走（根布局里不知道是哪种） */
function DocumentLanguage() {
  const { language } = useI18n();
  useEffect(() => {
    document.documentElement.lang = HTML_LANG[language];
  }, [language]);
  return <meta name="description" content={ROOT_TEXTS[language].description} />;
}

/** 登录结束：刚改过密码的、该回外部登录那边确认一次的，去登录页，在那里交代；别的提示一次，给去登录的按钮。登录后回到当前页 */
function SessionExpiryNotice() {
  const { t } = useI18n();
  const router = useRouter();
  const pathname = usePathname();
  const onExpired = useCallback(
    () => {
      const { passwordChange, signInAgain } = useAuthStore.getState();
      if (passwordChange) return router.replace(paths.login(paths.account()));
      const signIn = paths.login(pathname + window.location.search);
      if (signInAgain) return pathname === paths.login() ? undefined : router.replace(signIn); // 已经在登录页上的留在原地，要回到哪没变
      toast(t.ui.common.sessionExpired, { duration: Infinity, action: { label: t.ui.common.login, onClick: () => router.push(signIn) } });
    },
    [t, router, pathname],
  );
  useSessionExpiry(onExpired);
  return null;
}

/** 收到的内容和这一版网页对不上时的恢复 */
function UnreadableRecovery() {
  useUnreadableRecovery();
  return null;
}

function ThemedToaster() {
  const { theme } = useUiTheme();
  return <Toaster theme={theme} position="bottom-center" toastOptions={{ className: "ui-toast" }} />;
}

export function NextProviders({ children }: { children: React.ReactNode }) {
  const [queryClient] = useState(createQueryClient);
  useFullTextOnHover();
  usePatientNavigation();
  return (
    <QueryClientProvider client={queryClient}>
      <SessionBootstrap />
      <UiThemeProvider>
        <I18nProvider>
          <DocumentLanguage />
          <ThemedToaster />
          <SessionExpiryNotice />
          <UnreadableRecovery />
          {children}
        </I18nProvider>
      </UiThemeProvider>
    </QueryClientProvider>
  );
}
