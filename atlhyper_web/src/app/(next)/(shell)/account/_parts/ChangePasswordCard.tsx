"use client";

/**
 * 改自己的密码。凭寄到自己邮箱的验证码，或凭现在的密码（没有邮箱、没配发信时），凭哪样由后端说（by）。
 * 改完全部退出，这台也是：去登录页，在那里说改好了
 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { accountFailure } from "@/lib/login/account-failure";
import { enteredCode, mailedCodeStore } from "@/lib/login/mailed-code";
import { changeOwnPasswordMutation, sendOwnPasswordCodeMutation } from "@/queries/session";
import { useAuthStore } from "@/store/authStore";
import type { OwnAccount, UserInfo } from "@/types/auth";
import { AccountFailureNote } from "@/ui/account/AccountFailureNote";
import { CodeField, ResendButton } from "@/ui/account/MailedCodeFields";
import { NewPasswordFields, samePassword } from "@/ui/account/NewPasswordFields";
import { useMailedCode } from "@/ui/account/useMailedCode";
import { fill } from "@/lib/format/template";
import { Btn } from "@/ui/primitives/basic";
import { Card, CardBody, Field, Note } from "@/ui/primitives/layout";
import { AccessPending } from "@/ui/states/Connection";
import { LoadingLines } from "@/ui/states/LoadingLines";

export function ChangePasswordCard({ user, by }: { user: UserInfo; /** 还没取到时不给 */ by: OwnAccount["passwordBy"] | undefined }) {
  const { t, language } = useI18n();
  const a = t.ui.account;
  const what = `change-password:${user.id}`;
  const code = useMailedCode(what);
  const [typed, setTyped] = useState("");
  const [current, setCurrent] = useState("");
  const [draft, setDraft] = useState({ next: "", again: "" });
  const send = useMutation(sendOwnPasswordCodeMutation());
  const change = useMutation(changeOwnPasswordMutation());
  const byCode = by === "code";
  const isAdmin = useCan()("user.manage");
  const accessFailed = useAuthStore((s) => s.meFailures > 0); // 该凭哪样没取到：说连不上，不一直转圈

  /** 该凭的换了一样（管理员刚配好或去掉了发信）：重读一次，这张卡片跟着变 */
  const followProof = (error: unknown) => void (accountFailure(error).kind === "proofChanged" && useAuthStore.getState().refreshMe());
  const sendCode = (again: boolean) => {
    change.reset();
    send.mutate(language, {
      onSuccess: (answer) => {
        code.record(user.email, answer);
        if (again) toast(a.mail.resent);
      },
      onError: followProof,
    });
  };
  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    send.reset();
    // 改好了这张卡片就不在了，mutate 里给的回调那时不会再调：用它返回的结果
    change
      .mutateAsync(byCode ? { code: enteredCode(typed), newPassword: draft.next } : { currentPassword: current, newPassword: draft.next })
      .then(() => mailedCodeStore.drop(what), followProof);
  };
  const failed = change.isError ? change : send.isError ? send : null;

  return (
    <Card className="c6" title={a.changeTitle} aside={by && <span>{byCode ? fill(a.byCode, { email: user.email }) : a.byCurrent}</span>}>
      {!by && (accessFailed ? <CardBody><AccessPending /></CardBody> : <LoadingLines lines={3} />)}
      {by && (
        <CardBody>
          <form className="col" style={{ gap: 12, maxWidth: 420 }} onSubmit={submit}>
            <p className="sm mut">{a.changeBody}</p>
            {byCode && !code.mailed ? (
              <span>
                <Btn variant="primary" disabled={send.isPending} onClick={() => sendCode(false)}>{send.isPending ? t.ui.common.working : a.mail.sendMine}</Btn>
              </span>
            ) : (
              <>
                {/* 给密码管理器认账号用，看不见 */}
                <input type="text" autoComplete="username" value={user.username || user.email} readOnly hidden />
                {byCode && code.mailed ? (
                  <>
                    <Note tone="acc">{fill(a.addEmail.sent, { email: code.mailed.email, minutes: code.mailed.codeMinutes })}</Note>
                    <CodeField value={typed} onChange={setTyped} />
                  </>
                ) : (
                  <Field label={a.current} hint={user.email ? (isAdmin ? a.forgotAsAdmin : a.forgot) : undefined}>
                    <input className="input" type="password" autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} />
                  </Field>
                )}
                <NewPasswordFields draft={draft} onChange={setDraft} />
                <span className="row wrap">
                  <Btn type="submit" variant="primary" disabled={change.isPending || (byCode ? enteredCode(typed) : current) === "" || !samePassword(draft)}>
                    {change.isPending ? t.ui.common.working : a.change}
                  </Btn>
                  {byCode && <ResendButton resendIn={code.resendIn} pending={send.isPending} onResend={() => sendCode(true)} />}
                </span>
              </>
            )}
            {failed && <AccountFailureNote error={failed.error} sending={failed === send} extra={failed === change && accountFailure(change.error).kind === "noAnswer" && a.maybeDone} />}
          </form>
        </CardBody>
      )}
    </Card>
  );
}
