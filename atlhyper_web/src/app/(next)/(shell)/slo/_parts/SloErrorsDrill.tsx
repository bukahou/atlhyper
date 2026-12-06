"use client";

/**
 * 入口 5xx 分布的两句说明：错误预算按的窗口与那段时间的 5xx（与上表同一个数）；选中的那一格怎么往下看 ——
 * 背后的服务有链路数据时带着那一段时间跳到错误页（只看服务端的）与链路页，没有时写明只能看到入口这一层的计数。
 */
import type { SLODomainErrors, SLOErrorBucket } from "@/api/slo";
import { useI18n } from "@/i18n/context";
import { grouped } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { rangeText } from "@/ui/format/time";
import { paths } from "@/ui/paths";
import { UiLink } from "@/ui/primitives/basic";

/** 错误预算按的窗口与那段时间的 5xx；目标窗口这一轮没采到时为空串 */
export function targetNote(d: SLODomainErrors, e: { sameWindow: string; otherWindow: string }): string {
  const bad = d.target.bad;
  if (bad === null || bad === undefined) return "";
  return fill(d.target.sameWindow ? e.sameWindow : e.otherWindow, { days: d.target.windowDays, bad: grouped(bad) });
}

export function SloErrorsDrill({ bucket, backends }: { bucket: SLOErrorBucket; backends: SLODomainErrors["backends"] }) {
  const { t } = useI18n();
  const e = t.ui.slo.errors;
  // 5xx 出在哪几个后端就看哪几个；这段时间都没有 5xx 时列全部
  const withErrors = backends.filter((b) => b.errors5xx > 0);
  const shown = withErrors.length > 0 ? withErrors : backends;
  const traced = shown.filter((b) => b.hasTraces && b.traceService);
  const untraced = shown.filter((b) => !b.hasTraces);
  const range = { from: bucket.from, to: bucket.to };
  return (
    <div className="stack" style={{ gap: 4 }}>
      <b className="sm">{fill(e.picked, { range: rangeText(bucket.from, bucket.to), n5: grouped(bucket.errors5xx), n4: grouped(bucket.errors4xx) })}</b>
      {traced.map((b) => (
        <div key={`${b.namespace}/${b.service}`} className="row wrap sm">
          <UiLink href={paths.errors(b.traceService, { ...range, class: "server" })}>{fill(e.toErrors, { service: b.traceService })} →</UiLink>
          <UiLink href={paths.traces(b.traceService, range)}>{fill(e.toTraces, { service: b.traceService })} →</UiLink>
        </div>
      ))}
      {untraced.length > 0 && <p className="xs mut2">{fill(e.noTraces, { services: untraced.map((b) => b.service).join("、") })}</p>}
    </div>
  );
}
