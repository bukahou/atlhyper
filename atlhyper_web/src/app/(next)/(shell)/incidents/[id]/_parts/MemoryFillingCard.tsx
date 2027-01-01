"use client";

/**
 * 「内存快到上限」的事件：这一次启动以来的内存、上限线、估的到上限的那一段时间。几个数与曲线都由后端给；没有这条证据时不显示。
 */
import type { IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format/number";
import { memoryFillingChart } from "@/lib/incident/memory-filling";
import { ChartCard, TimeChart } from "@/ui/charts/TimeChart";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";

const bytes = (v: number) => formatBytes(v, 0);

export function MemoryFillingCard({ x, now }: { x: IncidentDetail; now: Date }) {
  const { t } = useI18n();
  const c = t.aiops.detail.memoryFilling;
  const m = x.evidence.find((e) => e.memory)?.memory;
  if (!m) return null;
  const chart = memoryFillingChart(m, c);
  const at = (iso: string) => shortDateTime(iso, now);
  return (
    <ChartCard
      className="c12"
      title={c.title}
      sub={fill(c.now, { pod: m.pod, container: m.container, now: bytes(m.nowBytes), limit: bytes(m.limitBytes), since: at(m.since), perHour: bytes(m.perHourBytes) })}
    >
      <TimeChart
        points={chart.points}
        span={chart.span}
        marks={chart.marks}
        format={bytes}
        scale="binary"
        label={c.title}
        empty={c.empty}
        refLine={{ value: m.limitBytes, label: fill(c.limitLine, { limit: bytes(m.limitBytes) }) }}
      />
      <div className="cc-hd">
        <div>
          <b>
            {fill(c.full, { from: at(m.fullFrom), to: at(m.fullTo) })}
            {m.pods > 1 && ` · ${fill(c.pods, { n: m.pods })}`}
          </b>
          <span>{c.advice}</span>
        </div>
      </div>
    </ChartCard>
  );
}
