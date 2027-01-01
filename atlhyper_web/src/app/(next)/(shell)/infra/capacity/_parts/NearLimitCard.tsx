"use client";

/**
 * 内存一直贴着上限的容器（一个都没有时整块不出现）：哪个、用了多少还差多少、上限、多久了、还在涨还是平的。列哪几个、先后都由后端定（现在的情况，不是几小时算一次的）。
 */
import type { CapacityForecastList } from "@/api/capacity";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { shortDateTime, spanText } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { objectHref } from "@/ui/incidents/links";
import { MeterValue, Tag, UiLink } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";

export function NearLimitCard({ data }: { data: CapacityForecastList["nearLimit"] }) {
  const { t } = useI18n();
  const s = t.ui.capacity.nearLimit;
  const now = useNow(60_000);
  if (data.items.length === 0) return null;
  return (
    <Card title={s.title} aside={<span>{fill(s.aside, { percent: data.percent, hours: data.hours })}</span>} className="c12 cap-near">
      <Table
        label={s.title}
        columns={[
          { key: "what", header: s.colWhat, width: "minmax(160px,2fr)" },
          { key: "now", header: s.colNow, width: "minmax(130px,1fr)" },
          { key: "limit", header: s.colLimit, width: "90px", align: "right" },
          { key: "for", header: s.colFor, width: "minmax(130px,1fr)" },
          { key: "trend", header: s.colTrend, width: "90px" },
        ]}
        rows={data.items.map((x) => {
          const href = objectHref(x.type, x.namespace, x.name);
          return {
            key: `${x.type}/${x.namespace}/${x.name}/${x.container}`,
            cells: {
              what: (
                <span className="two">
                  <b>{href ? <UiLink href={href}>{x.name}</UiLink> : x.name}</b>
                  <small>{fill(x.pods > 1 ? s.whatPods : s.what, { namespace: x.namespace, container: x.container, n: x.pods })}</small>
                </span>
              ),
              now: (
                <span className="two">
                  <MeterValue value={x.usedPct} tone="warn">{x.usedPct}%</MeterValue>
                  <small>{fill(s.left, { left: formatBytes(x.leftBytes, 1) })}</small>
                </span>
              ),
              limit: <span className="num">{formatBytes(x.limitBytes, 1)}</span>,
              for: (
                <span className="two">
                  <b>{spanText((now.getTime() - new Date(x.since).getTime()) / 1000, t.ui.insight.span)}</b>
                  <small>{fill(x.atLeast ? s.atLeast : s.since, { time: shortDateTime(x.since, now) })}</small>
                </span>
              ),
              trend: <Tag tone={x.rising ? "warn" : ""}>{x.rising ? s.rising : s.flat}</Tag>,
            },
          };
        })}
      />
      <div className="card-ft">{[data.total > data.items.length && fill(s.more, { n: data.total }), s.note].filter(Boolean).join(t.ui.join.sentence)}</div>
    </Card>
  );
}
