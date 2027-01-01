"use client";

/**
 * 每个时段的错误次数，细细一条，旁边写占多少请求（几种几次、集中在谁身上，上面那句说过了）：服务端新出现的那几种（红）叠在其余之上。桶的起点与宽度由后端给。
 */
import type { ErrorGroupList } from "@/api/errors";
import { useI18n } from "@/i18n/context";
import { StackedBars } from "@/ui/charts/StackedBars";
import { bucketTimes } from "@/ui/errors/format";
import { grouped } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";

export function ErrorsChart({ list }: { list: ErrorGroupList }) {
  const { t } = useI18n();
  const c = t.ui.errors.chart;
  const n = list.perStep.old.length;
  const times = bucketTimes(list.from, list.stepSeconds, n);
  const points = list.perStep.old.map((old, i) => ({ old, fresh: list.perStep.fresh[i] ?? 0 }));
  if (list.summary.occurrences === 0) return null; // 清单已经说了没有出错
  const longRange = list.stepSeconds >= 3600;
  const sm = list.summary;
  return (
    <section className="card err-bars c12">
      <header>
        <b title={c.sub}>{c.title}</b>
        {sm.errorRequestPct > 0 && <span>{fill(c.share, { pct: sm.errorRequestPct })}</span>}
        <span className="legend">
          <span><i />{c.old}</span>
          <span><i className="crit" />{c.fresh}</span>
        </span>
      </header>
      <StackedBars
        points={points}
        times={times}
        height={44}
        layers={[
          { key: "old", label: c.old, color: "var(--fg4)" },
          { key: "fresh", label: c.fresh, color: "var(--crit)" },
        ]}
        label={c.title}
        empty={c.empty}
        format={(v) => fill(c.unit, { n: grouped(v) })}
        tickLabel={longRange ? (iso) => shortDateTime(iso, new Date()) : undefined}
      />
    </section>
  );
}
