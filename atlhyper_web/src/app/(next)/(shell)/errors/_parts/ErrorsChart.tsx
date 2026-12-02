"use client";

/**
 * 每个时段的错误次数：新出现或又出现的那几种（红）叠在其余之上。桶的起点与宽度由后端给。
 */
import type { ErrorGroupList } from "@/api/errors";
import { useI18n } from "@/i18n/context";
import { StackedBars } from "@/ui/charts/StackedBars";
import { bucketTimes } from "@/ui/errors/format";
import { grouped } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";

export function ErrorsChart({ list }: { list: ErrorGroupList }) {
  const { t } = useI18n();
  const c = t.ui.errors.chart;
  const n = list.perStep.old.length;
  const times = bucketTimes(list.from, list.stepSeconds, n);
  const points = list.perStep.old.map((old, i) => ({ old, fresh: list.perStep.fresh[i] ?? 0 }));
  const longRange = list.stepSeconds >= 3600;
  return (
    <section className="card cc c12">
      <div className="cc-hd">
        <div>
          <b>{c.title}</b>
          <span>{c.sub}</span>
        </div>
        <div className="row">
          <div className="legend">
            <span><i />{c.old}</span>
            <span><i className="crit" />{c.fresh}</span>
          </div>
          <strong>
            {grouped(list.summary.occurrences)}
            <small>{t.ui.errors.stats.occurrencesUnit}</small>
          </strong>
        </div>
      </div>
      <StackedBars
        points={points}
        times={times}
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
