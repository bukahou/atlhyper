"use client";

/** 要只读账号才看得到自己的数的一套怎么给：三步都由后端写好整段，这里只摆出来、能复制。密码是占位的，由他自己在命令里换，⛔ 页面不收 */
import type { MiddlewareSystem } from "@/api/middleware";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { CopyLine } from "@/ui/primitives/CopyLine";
import { Card, CardBody } from "@/ui/primitives/layout";

export function AccessCard({ system: x }: { system: MiddlewareSystem }) {
  const { t } = useI18n();
  const s = t.ui.middleware.access;
  const a = x.access;
  if (!a) return null;
  if (!a.mounted) return <Card title={s.title} className="c12"><CardBody><p>{s.notMounted}</p></CardBody></Card>;
  const wrong = a.keys.filter((k) => k.problem !== "");
  const says = (code: string) => {
    if (code === "create") return x.kind === "redis" ? s.createRedis : s.create;
    return code === "put" ? s.put : s.restart;
  };
  return (
    <Card title={s.title} aside={<span>{s.scope}</span>} className="c12">
      <CardBody>
        {wrong.map((k) => <p key={k.key}><b className="mono brk">{k.key}</b>{t.ui.join.colon}{s.problems[k.problem]}</p>)}
        <ol className="steps-text mw-steps">
          {a.steps.map((step) => (
            <li key={step.code}>
              <p>{fill(says(step.code), { word: a.placeholder, encrypted: a.encrypted })}</p>
              <CopyLine text={step.text} failed={s.copyFailed} />
            </li>
          ))}
        </ol>
        {a.steps.length > 0 && !a.steps.some((step) => step.code === "restart") && <p>{s.noRestart}</p>}
      </CardBody>
    </Card>
  );
}
