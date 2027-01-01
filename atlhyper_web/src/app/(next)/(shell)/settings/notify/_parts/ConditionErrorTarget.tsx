"use client";

/**
 * 错误类条件的「看谁」：标题与错误页同一套起名（有类型写类型，没有写出错的地方：操作，或「调用 被调方：操作」），
 * 下一行写服务与状态码，指纹放在最后一行小字。按旧分法记的那一种加黄字与改盯的链接。
 * 内容由后端给（被调的路径与对端按 traces.read 裁好）；库里已没有这一种时只写指纹。
 */
import Link from "next/link";
import type { AlertCondition } from "@/api/conditions";
import { useI18n } from "@/i18n/context";
import { errorSubline, errorTitle } from "@/ui/errors/format";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";

export function ConditionErrorTarget({ cond }: { cond: AlertCondition }) {
  const { t } = useI18n();
  const c = t.ui.notify.cond;
  const words = t.ui.errors.table;
  const fp = cond.target.name;
  const g = cond.targetError;
  if (!g) {
    return <Link href={paths.error(fp)}>{fill(t.ui.incidents.watchingUnknownError, { fingerprint: fp })}</Link>;
  }
  const service = [g.namespace, g.service].filter(Boolean).join("/");
  return (
    <span className="stack">
      <Link href={paths.error(fp)}>{errorTitle(g, words)}</Link>
      <small className="mut2">{[fill(c.errorService, { service }), errorSubline(g, words)].filter(Boolean).join(" · ")}</small>
      <small className="mut2 mono">{fill(c.errorFingerprint, { fingerprint: fp })}</small>
      {g.regrouped && (
        <>
          <small className="t-warn">{c.regrouped}</small>
          <Link className="sm" href={paths.errors({ name: g.service, namespace: g.namespace, env: undefined })}>{fill(c.regroupedHint, { service: g.service })}</Link>
        </>
      )}
    </span>
  );
}
