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
import { AccessPending, useAccessPendingText } from "./Connection";
import { fill } from "@/lib/format/template";

/** 权限还没取到时（取到之前一律视为无权限）先显示「正在确认权限」或「连不上」，取到了还没有才显示锁 */
export function Locked({ need, note }: { need: Permission; note?: ReactNode }) {
  const loginHref = useLoginHref();
  const { t } = useI18n();
  const text = useLockText(need, "see");
  const ready = useSessionReady();
  if (!ready) return <AccessPending />;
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
  const pending = useAccessPendingText();
  return <LockedBtn title={ready ? text.title : pending}>{children}</LockedBtn>;
}

/** 一句话里写明要什么权限：模板里的 {need} 填「『运维』权限」 */
export function NeedText({ need, text, values }: { need: Permission; text: string; values?: Record<string, string | number> }) {
  const lock = useLockText(need);
  return <>{fill(text, { ...values, need: lock.need })}</>;
}
