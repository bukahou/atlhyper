"use client";

/** 一个接口的请求各花了多久：一根柱子一段，慢的（P95 起）标黄，点一根只看那一段的。每根宽的比例相同，几毫秒与几秒的都看得清 */
import type { OperationLatency } from "@/api/observe-apm";
import { useI18n } from "@/i18n/context";
import { grouped, msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";

type Bar = OperationLatency["bars"][number];

export function LatencySpread({ data, p95Ms, picked, onPick }: { data: OperationLatency; /** 清单上那一行的 P95 */ p95Ms: number; picked: Bar | null; onPick: (bar: Bar | null) => void }) {
  const { t } = useI18n();
  const s = t.ui.traces.spread;
  const units = t.ui.services.units;
  const title = fill(s.title, { n: grouped(data.requests) });
  return (
    <>
      <h3>{title}</h3>
      <div className="spread" role="group" aria-label={title}>
        {data.bars.map((b) => {
          const on = picked?.fromMs === b.fromMs;
          const label = fill(s.bar, { from: msText(b.fromMs, units), to: msText(b.toMs, units), n: grouped(b.count) });
          return (
            <button key={b.fromMs} type="button" className={[b.slow && "slow", on && "on"].filter(Boolean).join(" ")} aria-pressed={on} aria-label={label} title={label} disabled={b.count === 0} onClick={() => onPick(on ? null : b)}>
              <u style={{ height: `${b.heightPct}%` }} />
            </button>
          );
        })}
      </div>
      <p className="spread-ax">
        <span>{msText(data.minMs, units)}</span>
        {data.bars.some((b) => b.slow) && <span className="t-warn">{fill(s.p95, { ms: msText(p95Ms, units) })}</span>}
        <span>{msText(data.maxMs, units)}</span>
      </p>
    </>
  );
}
