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

export function Locked({ need, note }: { need: Permission; note?: ReactNode }) {
  const loginHref = useLoginHref();
  const { t } = useI18n();
  const text = useLockText(need, "see");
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
  return <LockedBtn title={text.title}>{children}</LockedBtn>;
}
