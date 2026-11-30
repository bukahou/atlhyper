"use client";

/**
 * 旧界面的提示条容器。调用入口在 lib/toast（新旧界面共用），这里转出给旧页面沿用。
 */
import { Toaster } from "sonner";
import { useI18n } from "@/i18n/context";
import { useTheme } from "@/theme/context";

export { toast } from "@/lib/toast";

/** 在 Layout 里挂一次 */
export function ToastContainer() {
  const { resolvedTheme } = useTheme();
  const { t } = useI18n();
  return (
    <Toaster
      position="top-right"
      theme={resolvedTheme}
      richColors
      closeButton
      containerAriaLabel={t.common.notificationsRegion}
      toastOptions={{ closeButtonAriaLabel: t.common.close }}
    />
  );
}
