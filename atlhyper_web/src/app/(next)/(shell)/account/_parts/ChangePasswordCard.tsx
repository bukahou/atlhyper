"use client";

/** 改自己的密码：现在的一遍、新的两遍。改完全部退出，这台也是：去登录页，在那里说改好了 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { accountFailure } from "@/lib/account-failure";
import { changeOwnPasswordMutation } from "@/queries/session";
import { AccountFailureNote } from "@/ui/account/AccountFailureNote";
import { NewPasswordFields, samePassword } from "@/ui/account/NewPasswordFields";
import { Btn } from "@/ui/primitives/basic";
import { Card, CardBody, Field } from "@/ui/primitives/layout";

export function ChangePasswordCard({ username }: { username: string }) {
  const { t } = useI18n();
  const a = t.ui.account;
  const [current, setCurrent] = useState("");
  const [draft, setDraft] = useState({ next: "", again: "" });
  const change = useMutation(changeOwnPasswordMutation());
  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    change.mutate({ currentPassword: current, newPassword: draft.next });
  };
  return (
    <Card className="c12" title={a.changeTitle}>
      <CardBody>
        <form className="col" style={{ gap: 12, maxWidth: 380 }} onSubmit={submit}>
          <p className="sm mut">{a.changeBody}</p>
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
          {change.isError && <AccountFailureNote error={change.error} extra={accountFailure(change.error).kind === "noAnswer" && a.maybeDone} />}
        </form>
      </CardBody>
    </Card>
  );
}
