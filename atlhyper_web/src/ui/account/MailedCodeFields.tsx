"use client";

/** 填验证码的一格与「重新发送」（没到时候点不了，写着还要等几秒）。几位数字由后端给。这一格出现时光标就在里面：刚点过寄，下一步就是填它 */
import { useEffect, useRef } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { accountRulesQuery } from "@/queries/session";
import { fill } from "@/lib/format/template";
import { Btn } from "@/ui/primitives/basic";
import { Field } from "@/ui/primitives/layout";

export function CodeField({ value, onChange }: { value: string; onChange: (code: string) => void }) {
  const m = useI18n().t.ui.account.mail;
  const digits = useQuery(accountRulesQuery()).data?.codeDigits;
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => input.current?.focus(), []);
  return (
    <Field label={digits ? fill(m.code, { digits }) : m.anyCode}>
      <input ref={input} className="input mono" type="text" inputMode="numeric" autoComplete="one-time-code" spellCheck={false} value={value} onChange={(e) => onChange(e.target.value)} />
    </Field>
  );
}

/** plain = 写成一句话的样子（登录、设密码这种窄卡片里） */
export function ResendButton({ resendIn, pending, onResend, plain }: { resendIn: number; pending: boolean; onResend: () => void; plain?: boolean }) {
  const { t } = useI18n();
  const m = t.ui.account.mail;
  const text = pending ? t.ui.common.working : resendIn > 0 ? fill(m.resendIn, { n: resendIn }) : m.resend;
  const disabled = pending || resendIn > 0;
  return plain ? <button type="button" className="linklike" disabled={disabled} onClick={onResend}>{text}</button> : <Btn disabled={disabled} onClick={onResend}>{text}</Btn>;
}
