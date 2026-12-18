"use client";

/**
 * 没权限：原地显示锁和原因，不整块消失（权限模型的展示规则）。
 */
import type { ReactNode } from "react";
import { useI18n } from "@/i18n/context";
import type { Permission } from "@/types/auth";
import { Icon } from "@/ui/primitives/icons";
import { Btn, LockedBtn } from "@/ui/primitives/basic";
import { useLockText } from "@/ui/hooks/useLockText";
import { useLoginHref } from "@/ui/hooks/useLoginHref";
import { useSessionReady } from "@/hooks/useSessionReady";

/** 权限还没取到时（加载完之前一律视为无权限）先显示「正在确认权限」，取到了还没有才显示锁 */
export function Locked({ need, note }: { need: Permission; note?: ReactNode }) {
  const loginHref = useLoginHref();
  const { t } = useI18n();
  const text = useLockText(need, "see");
  const ready = useSessionReady();
  if (!ready) {
    return (
      <div className="lock" aria-busy="true">
        <span>{t.ui.states.checkingAccess}</span>
      </div>
    );
  }
  return (
    <div className="lock">
      <Icon name="lock" />
      <b>{text.title}</b>
      <span>{note ?? text.hint}</span>
      {!text.loggedIn && <Btn small href={loginHref}>{t.ui.common.login}</Btn>}
    </div>
  );
}

/** 没权限的操作按钮 */
export function LockedAction({ need, children }: { need: Permission; children: ReactNode }) {
  const text = useLockText(need, "do");
  const ready = useSessionReady();
  const { t } = useI18n();
  return <LockedBtn title={ready ? text.title : t.ui.states.checkingAccess}>{children}</LockedBtn>;
}
