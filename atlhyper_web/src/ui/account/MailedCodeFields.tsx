"use client";

/** 填验证码的一格与「重新发送」（没到时候点不了，写着还要等几秒）。几位数字由后端给 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { accountRulesQuery } from "@/queries/session";
import { fill } from "@/ui/format/template";
import { Btn } from "@/ui/primitives/basic";
import { Field } from "@/ui/primitives/layout";

export function CodeField({ value, onChange }: { value: string; onChange: (code: string) => void }) {
  const m = useI18n().t.ui.account.mail;
  const digits = useQuery(accountRulesQuery()).data?.codeDigits;
  return (
    <Field label={digits ? fill(m.code, { digits }) : m.anyCode}>
      <input className="input mono" type="text" inputMode="numeric" autoComplete="one-time-code" spellCheck={false} value={value} onChange={(e) => onChange(e.target.value)} />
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
