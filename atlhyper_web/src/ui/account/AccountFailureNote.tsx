"use client";

/** 交密码、交验证码、寄验证码没成：说原因（规则与要等多久来自后端）。wrong 两句登录页另有说法，由调用方给 */
import { useI18n } from "@/i18n/context";
import { accountFailure, passwordProblem } from "@/lib/login/account-failure";
import { fill } from "@/lib/format/template";
import { Note } from "@/ui/primitives/layout";

/** 等几秒写秒，再久写分钟 */
const SECONDS_UP_TO = 90;

export function AccountFailureNote({ error, wrong, sending, extra }: { error: unknown; wrong?: { wrong: string; wrongWithLock: string }; /** 没成的是寄验证码 */ sending?: boolean; extra?: React.ReactNode }) {
  const { t } = useI18n();
  const a = t.ui.account;
  const rejected = passwordProblem(error);
  const { kind, params } = accountFailure(error);
  const texts = { ...a.failures, ...wrong };
  const text = () => {
    if (rejected) return fill(a.passwordProblems[rejected.problem] ?? a.passwordRejected, rejected.params);
    if (sending && kind === "busy" && params.seconds) return fill(params.seconds <= SECONDS_UP_TO ? a.mail.tooSoon : a.mail.tooMany, params);
    if (sending && kind === "noAnswer") return texts.noAnswer + t.ui.join.sentence + a.mail.maybeSent;
    return fill(kind === "wrong" && params.attempts ? texts.wrongWithLock : texts[kind], params);
  };
  return (
    <Note tone="crit" icon="alert">
      {text()}
      {extra && <>{t.ui.join.sentence}{extra}</>}
    </Note>
  );
}
