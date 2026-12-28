"use client";

/** 交密码、交设定码没成：说原因（规则与要等多久来自后端）。wrong 两句登录页另有说法，由调用方给 */
import { useI18n } from "@/i18n/context";
import { accountFailure, passwordProblem } from "@/lib/account-failure";
import { fill } from "@/ui/format/template";
import { Note } from "@/ui/primitives/layout";

export function AccountFailureNote({ error, wrong, extra }: { error: unknown; wrong?: { wrong: string; wrongWithLock: string }; extra?: React.ReactNode }) {
  const { t } = useI18n();
  const a = t.ui.account;
  const rejected = passwordProblem(error);
  const failure = accountFailure(error);
  const texts = { ...a.failures, ...wrong };
  const text = rejected
    ? fill(a.passwordProblems[rejected.problem] ?? a.passwordRejected, rejected.params)
    : fill(failure.kind === "wrong" && failure.params.attempts ? texts.wrongWithLock : texts[failure.kind], failure.params);
  return (
    <Note tone="crit" icon="alert">
      {text}
      {extra && <>{t.ui.join.sentence}{extra}</>}
    </Note>
  );
}
