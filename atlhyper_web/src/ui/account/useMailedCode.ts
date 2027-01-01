"use client";

/**
 * 验证码寄出之后：寄到哪、还要等几秒才能再寄。记在这个标签页里，刷新页面还在第二步。
 * what = 哪一件事（设密码、改密码、补邮箱；后两件带上是谁）
 */
import { useState } from "react";
import { mailedCodeStore, secondsUntilResend, type MailedCode } from "@/lib/login/mailed-code";
import { useNow } from "@/ui/hooks/useNow";

export interface MailedCodeState {
  /** 还没寄为 null */
  mailed: MailedCode | null;
  resendIn: number;
  /** 寄出去了；answer 是后端回的 */
  record: (email: string, answer: { resendAfterSeconds: number; codeMinutes: number }) => void;
  /** 用掉了，或换一个邮箱：回到第一步 */
  clear: () => void;
}

export function useMailedCode(what: string): MailedCodeState {
  const [mailed, setMailed] = useState(() => mailedCodeStore.read(what));
  const now = useNow(1000);
  return {
    mailed,
    resendIn: mailed ? secondsUntilResend(mailed, now.getTime()) : 0,
    record: (email, answer) => {
      const next = { email, sentAt: Date.now(), ...answer };
      mailedCodeStore.keep(what, next);
      setMailed(next);
    },
    clear: () => {
      mailedCodeStore.drop(what);
      setMailed(null);
    },
  };
}
