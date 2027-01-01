"use client";

/**
 * 入口 5xx 分布的两句说明：错误预算按的窗口与那段时间的 5xx（与上表同一个数）；选中的那一格怎么往下看 ——
 * 背后的服务有链路数据时带着那一段时间跳到错误页与链路页，没有时写明只能看到入口这一层的计数。
 * 链路与错误只留最近几天（最早留到几时由后端给）：点中的那一天比它还早时写明，不给打开是空的链接。
 * 这一格有 5xx 时错误页先选服务端的；只有 4xx 时先选调用方的（并说明两边的数为什么对不上）；都没有时不给链接。
 */
import { useQuery } from "@tanstack/react-query";
import type { SLODomainErrors, SLOErrorBucket } from "@/api/slo";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useI18n } from "@/i18n/context";
import { signalFreshnessQuery } from "@/queries/observe-freshness";
import { grouped } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { rangeText, shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { paths } from "@/lib/paths";
import { UiLink } from "@/ui/primitives/basic";

/** 错误预算按的窗口与那段时间的 5xx；目标窗口这一轮没采到时为空串 */
export function targetNote(d: SLODomainErrors, e: { sameWindow: string; otherWindow: string }): string {
  const bad = d.target.bad;
  if (bad === null || bad === undefined) return "";
  return fill(d.target.sameWindow ? e.sameWindow : e.otherWindow, { days: d.target.windowDays, bad: grouped(bad) });
}

type ErrorBackend = SLODomainErrors["backends"][number];

/**
 * 选中的那一格往错误页的哪一类看、列哪几个后端：有 5xx → 服务端的，列 5xx 出在的后端（都没有时列全部）；
 * 只有 4xx → 调用方的，列全部后端（4xx 不分后端计）；都没有 → 不往下看
 */
export function drillOf(bucket: SLOErrorBucket, backends: ErrorBackend[]): { errorClass: "server" | "client"; shown: ErrorBackend[] } | null {
  if (bucket.errors5xx > 0) {
    const withErrors = backends.filter((b) => b.errors5xx > 0);
    return { errorClass: "server", shown: withErrors.length > 0 ? withErrors : backends };
  }
  if (bucket.errors4xx > 0) return { errorClass: "client", shown: backends };
  return null;
}

/** 这一格整个早于链路与错误最早留到的那一刻 */
export const beforeKept = (bucket: SLOErrorBucket, earliestAt: string | null | undefined): boolean => !!earliestAt && Date.parse(bucket.to) <= Date.parse(earliestAt);

export function SloErrorsDrill({ bucket, backends }: { bucket: SLOErrorBucket; backends: ErrorBackend[] }) {
  const { t } = useI18n();
  const e = t.ui.slo.errors;
  const now = useNow(60_000);
  const { clusterId } = useCurrentCluster();
  const earliestAt = useQuery(signalFreshnessQuery(clusterId)).data?.earliestAt;
  const drill = drillOf(bucket, backends);
  const range = { from: bucket.from, to: bucket.to };
  const head = <b className="sm">{fill(e.picked, { range: rangeText(bucket.from, bucket.to), n5: grouped(bucket.errors5xx), n4: grouped(bucket.errors4xx) })}</b>;
  if (drill === null) {
    return (
      <div className="stack" style={{ gap: 4 }}>
        {head}
        <p className="xs mut2">{e.nothingPicked}</p>
      </div>
    );
  }
  if (beforeKept(bucket, earliestAt)) {
    return (
      <div className="stack" style={{ gap: 4 }}>
        {head}
        <p className="xs mut2">{fill(e.tooOld, { time: shortDateTime(earliestAt, now) })}</p>
      </div>
    );
  }
  const traced = drill.shown.filter((b) => b.hasTraces && b.traceService);
  const untraced = drill.shown.filter((b) => !b.hasTraces);
  const toErrors = drill.errorClass === "server" ? e.toErrors : e.toClientErrors;
  return (
    <div className="stack" style={{ gap: 4 }}>
      {head}
      {traced.map((b) => (
        <div key={`${b.namespace}/${b.service}`} className="row wrap sm">
          <UiLink href={paths.errors({ name: b.traceService, namespace: b.namespace, env: undefined }, { ...range, class: drill.errorClass })}>{fill(toErrors, { service: b.traceService })} →</UiLink>
          <UiLink href={paths.traces({ name: b.traceService, namespace: b.namespace, env: undefined }, range)}>{fill(e.toTraces, { service: b.traceService })} →</UiLink>
        </div>
      ))}
      {drill.errorClass === "client" && traced.length > 0 && <p className="xs mut2">{e.clientMismatch}</p>}
      {untraced.length > 0 && <p className="xs mut2">{fill(e.noTraces, { services: untraced.map((b) => b.service).join(t.ui.join.list) })}</p>}
    </div>
  );
}
