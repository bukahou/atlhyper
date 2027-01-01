"use client";

/** 没有邮箱的账号补一个，与确认以前填的那个（预先填好，也可以换一个）：填邮箱收验证码，再交验证码。寄之前要先确认是本人：接口说要才弹小窗，填过的不动 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { reauthNeeded } from "@/lib/login/account-failure";
import { enteredCode } from "@/lib/login/mailed-code";
import { finishOwnEmailMutation, startOwnEmailMutation } from "@/queries/session";
import { AccountFailureNote } from "@/ui/account/AccountFailureNote";
import { CodeField, ResendButton } from "@/ui/account/MailedCodeFields";
import { useMailedCode } from "@/ui/account/useMailedCode";
import { useReauth } from "@/ui/account/useReauth";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { Btn } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";

export function AddEmail({ userId, unconfirmed, suggested }: { userId: number; /** 有一个还没确认过的 */ unconfirmed: boolean; suggested: string }) {
  const { t, language } = useI18n();
  const a = t.ui.account;
  const isAdmin = useCan()("user.manage");
  const code = useMailedCode(`add-email:${userId}`);
  const [email, setEmail] = useState(suggested);
  const [typed, setTyped] = useState("");
  const start = useMutation(startOwnEmailMutation());
  const finish = useMutation(finishOwnEmailMutation());
  const reauth = useReauth(paths.account());
  const send = (address: string) => {
    finish.reset();
    void reauth
      .guard(async () => code.record(address, await start.mutateAsync({ email: address, language })), null)
      .catch(() => {}); // 没寄成的原因写在下面
  };
  const confirm = (address: string) =>
    void finish
      .mutateAsync({ email: address, code: enteredCode(typed) })
      .then(() => {
        code.clear();
        toast(unconfirmed ? a.addEmail.confirmed : a.addEmail.done);
      })
      .catch(() => {}); // 同上
  const failed = [start, finish].find((m) => m.isError && !reauthNeeded(m.error));
  const mailed = code.mailed;
  return (
    <>
      <Note tone="warn" icon="alert">{unconfirmed ? a.addEmail.unconfirmed : isAdmin ? a.addEmail.why : a.addEmail.whyForMember}</Note>
      <form
        className="col"
        style={{ gap: 12, maxWidth: 420 }}
        noValidate // 是不是邮箱由后端说
        onSubmit={(e) => {
          e.preventDefault();
          if (mailed) confirm(mailed.email);
          else send(email.trim());
        }}
      >
        {mailed ? (
          <>
            <Note tone="acc">{fill(a.addEmail.sent, { email: mailed.email, minutes: mailed.codeMinutes })}</Note>
            <CodeField value={typed} onChange={setTyped} />
            <span className="row wrap">
              <Btn type="submit" variant="primary" disabled={finish.isPending || enteredCode(typed) === ""}>{finish.isPending ? t.ui.common.working : unconfirmed ? a.addEmail.confirmIt : a.addEmail.confirm}</Btn>
              <ResendButton resendIn={code.resendIn} pending={start.isPending} onResend={() => send(mailed.email)} />
              <Btn variant="ghost" onClick={code.clear}>{a.mail.otherEmail}</Btn>
            </span>
          </>
        ) : (
          <>
            <Field label={a.mail.address}>
              <input className="input" type="email" autoComplete="email" placeholder="name@example.com" value={email} onChange={(e) => setEmail(e.target.value)} />
            </Field>
            <span>
              <Btn type="submit" variant="primary" disabled={start.isPending || email.trim() === ""}>{start.isPending ? t.ui.common.working : a.mail.send}</Btn>
            </span>
          </>
        )}
        {failed && <AccountFailureNote error={failed.error} sending={failed === start} />}
      </form>
      {reauth.dialog}
    </>
  );
}
