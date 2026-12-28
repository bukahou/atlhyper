"use client";

/** 改自己的密码：现在的一遍、新的两遍。改完别的设备都退出，这台留着 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { accountFailure } from "@/lib/account-failure";
import { changeOwnPasswordMutation } from "@/queries/session";
import { useAuthStore } from "@/store/authStore";
import { AccountFailureNote } from "@/ui/account/AccountFailureNote";
import { NewPasswordFields, samePassword } from "@/ui/account/NewPasswordFields";
import { PasswordLeftovers } from "@/ui/account/PasswordLeftovers";
import { fill } from "@/ui/format/template";
import { Btn, UiLink } from "@/ui/primitives/basic";
import { Card, CardBody, Field, Note } from "@/ui/primitives/layout";
import { paths } from "@/ui/paths";

const EMPTY = { next: "", again: "" };

export function ChangePasswordCard({ username }: { username: string }) {
  const { t } = useI18n();
  const a = t.ui.account;
  const [current, setCurrent] = useState("");
  const [draft, setDraft] = useState(EMPTY);
  const expire = useAuthStore((s) => s.expire);
  const change = useMutation(changeOwnPasswordMutation());
  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    change.mutate(
      { currentPassword: current, newPassword: draft.next },
      {
        onSuccess: () => {
          setCurrent("");
          setDraft(EMPTY);
        },
      },
    );
  };
  const done = change.data;
  return (
    <Card className="c12" title={a.changeTitle} aside={<span>{a.changeAside}</span>}>
      <CardBody>
        <form className="col" style={{ gap: 12, maxWidth: 380 }} onSubmit={submit}>
          {/* 给密码管理器认账号用，看不见 */}
          <input type="text" autoComplete="username" value={username} readOnly hidden />
          <Field label={a.current} hint={a.forgot}>
            <input className="input" type="password" autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} />
          </Field>
          <NewPasswordFields draft={draft} onChange={setDraft} />
          <span>
            <Btn type="submit" variant="primary" disabled={change.isPending || current === "" || !samePassword(draft)}>
              {change.isPending ? t.ui.common.working : a.change}
            </Btn>
          </span>
          {done?.signedIn && <Note icon="check">{done.endedSessions > 0 ? fill(a.changedEnded, { n: done.endedSessions }) : a.changed}</Note>}
          {done && !done.signedIn && (
            <Note tone="warn">
              {a.changedSignInAgain + t.ui.join.sentence}<UiLink href={paths.login()} onClick={expire}>{a.signIn}</UiLink>
            </Note>
          )}
          {done?.signedIn && <PasswordLeftovers sessionsKept={done.sessionsKept} programsKept={done.programsKept} />}
          {done && !done.signedIn && (done.sessionsKept || done.programsKept) && <Note tone="warn" icon="alert">{a.sessionsKept.afterSignIn}</Note>}
          {change.isError && <AccountFailureNote error={change.error} extra={accountFailure(change.error).kind === "noAnswer" && a.maybeDone} />}
        </form>
      </CardBody>
    </Card>
  );
}
