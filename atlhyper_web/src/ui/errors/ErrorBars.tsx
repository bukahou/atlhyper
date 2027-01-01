"use client";

/**
 * 侧卡里的小柱图：每个时段出现几次。悬停一根柱写那一刻的次数；下面三个时刻是起点、中间、终点。
 */
import { crossesDays, clockText } from "@/lib/format/time";

export function ErrorBars({ counts, times, end, label, title, muted }: { counts: number[]; times: string[]; end: string; label: string; title: (at: string, n: number) => string; muted: boolean }) {
  const max = Math.max(1, ...counts);
  const to = Date.parse(end);
  const from = times.length > 0 ? Date.parse(times[0]) : to;
  const withDate = crossesDays(from, to);
  const at = (ms: number) => clockText(ms, withDate);
  return (
    <>
      <div className={`ed-bars${muted ? " muted" : ""}`} role="img" aria-label={label}>
        {counts.map((n, i) => (
          <span key={times[i]} title={title(at(Date.parse(times[i])), n)}>
            <i style={{ height: `${(n / max) * 100}%` }} />
          </span>
        ))}
      </div>
      <div className="ed-ax" aria-hidden="true">
        <span>{at(from)}</span>
        <span>{at((from + to) / 2)}</span>
        <span>{at(to)}</span>
      </div>
    </>
  );
}
