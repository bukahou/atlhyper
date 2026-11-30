"use client";

import { useState } from "react";
import { QueryClientProvider } from "@tanstack/react-query";
import { I18nProvider } from "@/i18n/context";
import { ThemeProvider } from "@/theme/context";
import { EntityDetailProvider } from "@/components/common/entity-detail";
import { useSessionBootstrap } from "@/hooks/useSessionBootstrap";
import { createQueryClient } from "@/queries/client";

/** 会话级数据（权限、集群列表）；要在 QueryClientProvider 之内 */
function SessionBootstrap() {
  useSessionBootstrap();
  return null;
}

export function Providers({ children }: { children: React.ReactNode }) {
  // 每个浏览器会话一份；放在 state 里，重新渲染时不会重建
  const [queryClient] = useState(createQueryClient);

  return (
    <QueryClientProvider client={queryClient}>
      <SessionBootstrap />
      <ThemeProvider>
        <I18nProvider>
          <EntityDetailProvider>{children}</EntityDetailProvider>
        </I18nProvider>
      </ThemeProvider>
    </QueryClientProvider>
  );
}
