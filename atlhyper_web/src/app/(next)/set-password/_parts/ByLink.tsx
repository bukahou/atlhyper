"use client";

/**
 * 凭管理员给的链接设密码（没配发信，或信收不到）：登录名是链接里的，改不了；⛔ 不自动提交 —— 聊天软件会预先打开链接，
 * 一打开就用掉的话本人就用不了了
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { acceptSetupCodeMutation, accountRulesQuery } from "@/queries/session";
import { AccountFailureNote } from "@/ui/account/AccountFailureNote";
import { NewPasswordFields, samePassword } from "@/ui/account/NewPasswordFields";
import { fill } from "@/lib/format/template";
import { Btn, UiLink } from "@/ui/primitives/basic";
import { Field } from "@/ui/primitives/layout";
import { paths } from "@/lib/paths";
import { OtherSignedIn } from "./OtherSignedIn";
import { hasMoreToSay, PasswordSet } from "./PasswordSet";
import { usePasswordSetting } from "./usePasswordSetting";

export function ByLink({ username, code, next }: { username: string; code: string; next: string }) {
  const { t } = useI18n();
  const a = t.ui.account;
  const rules = useQuery(accountRulesQuery()).data;
  const [password, setPassword] = useState({ next: "", again: "" });
  const { setting, submit, maybeDone } = usePasswordSetting(acceptSetupCodeMutation(), next, "linkInvalid");
  if (hasMoreToSay(setting.data)) return <PasswordSet answer={setting.data} next={next} />;
  return (
    <>
      {rules && <p className="mut sm">{fill(a.setup.byLink, { hours: rules.setupCodeHours })}</p>}
      <form
        className="col"
        style={{ gap: 12 }}
        onSubmit={(e) => {
          e.preventDefault();
          submit({ username, code, password: password.next });
        }}
      >
        <Field label={username.includes("@") ? a.email : a.username}>
          <input className="input mono" type="text" autoComplete="username" value={username} readOnly />
        </Field>
        <NewPasswordFields draft={password} onChange={setPassword} />
        <OtherSignedIn loginName={username} />
        <Btn type="submit" variant="primary" disabled={setting.isPending || setting.isSuccess || !samePassword(password)}>
          {setting.isPending ? t.ui.common.working : a.setup.submit}
        </Btn>
      </form>
      {setting.isError && <AccountFailureNote error={setting.error} extra={maybeDone && <>{a.maybeDone + t.ui.join.sentence}<UiLink href={paths.login(next)}>{a.signIn}</UiLink></>} />}
      <UiLink className="sm mut2 back" href={paths.login(next)}>{a.setup.backToLogin}</UiLink>
    </>
  );
}
