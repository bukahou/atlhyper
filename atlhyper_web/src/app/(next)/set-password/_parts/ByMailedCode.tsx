"use client";

/**
 * 凭寄到邮箱的验证码设密码：第一步填邮箱，第二步填码与新密码。在不在名单里，看到的都一样。
 * 寄到哪、什么时候寄的记在这个标签页里：刷新了还在第二步
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { accountFailure } from "@/lib/login/account-failure";
import { loginDraft } from "@/lib/login/login-draft";
import { enteredCode, mailedCodeStore, type MailedCode } from "@/lib/login/mailed-code";
import { accountRulesQuery, authProvidersQuery, finishPasswordMutation, startPasswordMutation } from "@/queries/session";
import { AccountFailureNote } from "@/ui/account/AccountFailureNote";
import { CodeField, ResendButton } from "@/ui/account/MailedCodeFields";
import { NewPasswordFields, samePassword } from "@/ui/account/NewPasswordFields";
import { useMailedCode, type MailedCodeState } from "@/ui/account/useMailedCode";
import { fill } from "@/lib/format/template";
import { Btn, UiLink } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { paths } from "@/lib/paths";
import { OtherSignedIn } from "./OtherSignedIn";
import { hasMoreToSay, PasswordSet } from "./PasswordSet";
import { usePasswordSetting } from "./usePasswordSetting";

/** 记在标签页里用的名字 */
export const SET_PASSWORD = "set-password";

export function ByMailedCode({ next }: { next: string }) {
  const code = useMailedCode(SET_PASSWORD);
  const [email, setEmail] = useState(() => code.mailed?.email ?? loginDraft.email());
  return code.mailed ? (
    <EnterCode mailed={code.mailed} code={code} next={next} />
  ) : (
    <AskForCode email={email} onEmail={setEmail} onSent={code.record} next={next} />
  );
}

function AskForCode({ email, onEmail, onSent, next }: { email: string; onEmail: (email: string) => void; onSent: MailedCodeState["record"]; next: string }) {
  const { t, language } = useI18n();
  const a = t.ui.account;
  const start = useMutation(startPasswordMutation());
  const address = email.trim();
  return (
    <>
      <p className="mut sm">{a.setup.desc}</p>
      <form
        className="col"
        style={{ gap: 12 }}
        noValidate // 是不是邮箱由后端说
        onSubmit={(e) => {
          e.preventDefault();
          start.mutate({ email: address, language }, { onSuccess: (answer) => onSent(address, answer) });
        }}
      >
        <Field label={a.mail.address}>
          <input className="input" type="email" autoComplete="username" placeholder="name@example.com" value={email} onChange={(e) => onEmail(e.target.value)} />
        </Field>
        <Btn type="submit" variant="primary" disabled={start.isPending || address === ""}>{start.isPending ? t.ui.common.working : a.mail.send}</Btn>
      </form>
      {start.isError && <AccountFailureNote error={start.error} sending />}
      <UiLink className="sm mut2 back" href={paths.login(next)}>{a.setup.backToLogin}</UiLink>
    </>
  );
}

function EnterCode({ mailed, code, next }: { mailed: MailedCode; code: MailedCodeState; next: string }) {
  const { t, language } = useI18n();
  const a = t.ui.account;
  const rules = useQuery(accountRulesQuery()).data;
  const external = useQuery(authProvidersQuery()).data?.map((p) => p.displayName).join(t.ui.join.list);
  const [typed, setTyped] = useState("");
  const [password, setPassword] = useState({ next: "", again: "" });
  const { setting, submit, maybeDone } = usePasswordSetting(finishPasswordMutation(), next, "mailCodeInvalid");
  const resend = useMutation(startPasswordMutation());
  const digits = enteredCode(typed);
  const complete = digits.length === (rules?.codeDigits ?? digits.length) && digits !== "";
  if (hasMoreToSay(setting.data)) return <PasswordSet answer={setting.data} next={next} />;

  const extra = maybeDone ? (
    <>{a.maybeDone + t.ui.join.sentence}<UiLink href={paths.login(next)}>{a.signIn}</UiLink></>
  ) : (
    setting.isError && accountFailure(setting.error).kind === "mailCodeInvalid" && a.setup.keepsFailing // 别人替他反复试错过的话，收到的码一天里都用不了
  );
  const sendAgain = () =>
    resend.mutate(
      { email: mailed.email, language },
      {
        onSuccess: (answer) => {
          code.record(mailed.email, answer);
          toast(a.mail.resent);
        },
      },
    );
  return (
    <>
      <Note tone="acc">{fill(a.setup.sent, { email: mailed.email, minutes: mailed.codeMinutes })}</Note>
      {external && <p className="xs mut2">{fill(a.setup.externalOnly, { providers: external })}</p>}
      <form
        className="col"
        style={{ gap: 12 }}
        onSubmit={(e) => {
          e.preventDefault();
          submit({ email: mailed.email, code: digits, newPassword: password.next }, () => mailedCodeStore.drop(SET_PASSWORD)); // 只丢记录：没退干净的要留在这里说
        }}
      >
        {/* 给密码管理器认账号用，看不见 */}
        <input type="text" autoComplete="username" value={mailed.email} readOnly hidden />
        <CodeField value={typed} onChange={setTyped} />
        <NewPasswordFields draft={password} onChange={setPassword} />
        <OtherSignedIn loginName={mailed.email} />
        <Btn type="submit" variant="primary" disabled={setting.isPending || setting.isSuccess || !complete || !samePassword(password)}>
          {setting.isPending ? t.ui.common.working : a.setup.submit}
        </Btn>
      </form>
      {setting.isError && <AccountFailureNote error={setting.error} extra={extra} />}
      {resend.isError && <AccountFailureNote error={resend.error} sending />}
      <p className="sm mut2 back">
        <button type="button" className="linklike" onClick={code.clear}>{a.mail.otherEmail}</button>
        {" · "}
        <ResendButton plain resendIn={code.resendIn} pending={resend.isPending} onResend={sendAgain} />
      </p>
    </>
  );
}
