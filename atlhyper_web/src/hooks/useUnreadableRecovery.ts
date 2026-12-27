"use client";

/**
 * 有块画不出来（收到的内容和这一版网页对不上）时：
 * 主控已经是另一版（网页也跟着换了）⇒ 自动刷新一次，有没保存的内容时只提示；还是这一版、或问不到 ⇒ 隔一会儿重取，好了就自己恢复。
 */
import { useEffect } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { fetchWebVersion } from "@/api/web-version";
import { env } from "@/config/env";
import { useI18n } from "@/i18n/context";
import { hasUnreadable, onUnreadable, retryUnreadable } from "@/lib/unreadable";
import { hasUnsavedInput, trackInput } from "@/lib/unsaved-input";
import { newVersionStep, reloadedFor, rememberReload, takeReloadNotice } from "@/lib/web-version";
import { REFRESH } from "@/queries/refresh";

/** 提示条只留一条，不叠 */
const NOTICE = "web-version";

export function useUnreadableRecovery() {
  const queryClient = useQueryClient();
  const { t } = useI18n();
  const s = t.ui.states.newVersion;

  useEffect(() => trackInput(), []);

  useEffect(() => {
    if (takeReloadNotice()) toast(s.reloaded, { id: NOTICE });
  }, [s]);

  useEffect(() => {
    let asking = false;
    const checkVersion = async () => {
      if (asking) return;
      asking = true;
      const served = await fetchWebVersion();
      asking = false;
      if (!hasUnreadable()) return; // 问的时候已经恢复了
      const unsaved = hasUnsavedInput();
      const step = served === null ? "none" : newVersionStep({ own: env.appVersion, served, reloadedFor: reloadedFor(served), unsaved });
      if (step === "none" || served === null) return;
      if (step === "reload" && rememberReload(served)) return window.location.reload();
      toast(unsaved ? s.unsaved : s.ready, { id: NOTICE, duration: Infinity, action: { label: s.reload, onClick: () => window.location.reload() } });
    };
    const stop = onUnreadable(() => void checkVersion());
    const timer = window.setInterval(() => {
      if (!hasUnreadable()) return;
      void checkVersion();
      // 离开了页面的那几份缓存要去掉：里面是认不出的内容，再画还是出错，也就永远走不到重取
      queryClient.removeQueries({ type: "inactive" });
      void queryClient.invalidateQueries();
      retryUnreadable();
    }, REFRESH.slow);
    return () => {
      stop();
      window.clearInterval(timer);
    };
  }, [queryClient, s]);
}
