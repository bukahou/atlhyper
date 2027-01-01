"use client";

/** 密码设好了，而还有话要说：这台没登录上，或以前的登录、外部程序没退干净。做完了自己走 */
import { useI18n } from "@/i18n/context";
import { PasswordLeftovers } from "@/ui/account/PasswordLeftovers";
import { Btn } from "@/ui/primitives/basic";
import { Note } from "@/ui/primitives/layout";
import { paths } from "@/lib/paths";
import type { PasswordSetAnswer } from "./usePasswordSetting";

export const hasMoreToSay = (answer: PasswordSetAnswer | undefined): answer is PasswordSetAnswer =>
  answer !== undefined && (answer.session === null || answer.sessionsKept || answer.programsKept);

export function PasswordSet({ answer: { session, sessionsKept, programsKept }, next }: { answer: PasswordSetAnswer; next: string }) {
  const { t } = useI18n();
  const a = t.ui.account;
  return (
    <>
      <Note icon="check">{session ? a.setup.done : a.setup.done + t.ui.join.sentence + a.changedSignInAgain}</Note>
      {session ? <PasswordLeftovers sessionsKept={sessionsKept} programsKept={programsKept} /> : (sessionsKept || programsKept) && <Note tone="warn" icon="alert">{a.sessionsKept.afterSignIn}</Note>}
      <Btn variant={session ? "" : "primary"} href={session ? next : paths.login(next)}>{session ? t.ui.login.goOn : a.signIn}</Btn>
    </>
  );
}
