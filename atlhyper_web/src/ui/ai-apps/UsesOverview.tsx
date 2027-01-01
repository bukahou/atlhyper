"use client";

/**
 * AI 应用页最上面三张：花了多少（token，输入分来自缓存的与新的）、失败几次、慢不慢，各带这段时间的走势；以及最近 7 天每天的 token（按用途）。
 * 数全部来自后端（汇总、分桶都已算好），这里只排版。
 */
import type { GenAIUses } from "@/api/genai";
import { StackedBars, type BarLayer } from "@/ui/charts/StackedBars";
import { ChartCard } from "@/ui/charts/TimeChart";
import { compactNumber } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { UiLink } from "@/ui/primitives/basic";
import { useGenAIText } from "./text";

/** 每天的图按用途上色（用途超过 8 种时后端已合成「其它」） */
const SERIES_COLORS = ["var(--series)", "var(--s2)", "var(--s3)", "var(--accent)", "var(--accent2)", "var(--warn-fill)", "var(--ok)", "var(--fg3)", "var(--fg4)"];

/** 图下面的图例：每种颜色是什么（与图用同一份 layers） */
function Legend({ layers }: { layers: BarLayer[] }) {
  return (
    <div className="legend">
      {layers.map((l) => (
        <span key={l.key}>
          <i style={{ background: l.color }} />
          {l.label}
        </span>
      ))}
    </div>
  );
}

export function UsesFigures({ uses }: { uses: GenAIUses }) {
  const { a, fullLabelOf, duration } = useGenAIText();
  const f = a.figures;
  const s = uses.summary;
  const heavy = s.heaviest;
  const chart = { times: uses.buckets.map((b) => b.at), empty: null, height: 84, tickLabel: uses.bucketSeconds >= 86400 ? (at: string) => at.slice(5, 10) : undefined };
  const tokens: BarLayer[] = [
    { key: "cacheRead", label: f.cacheRead, color: "color-mix(in srgb, var(--series) 45%, transparent)" },
    { key: "inputNew", label: f.inputNew, color: "var(--series)" },
    { key: "output", label: f.output, color: "var(--s2)" },
  ];
  const outcomes: BarLayer[] = [
    { key: "failed", label: f.failedBar, color: "var(--crit)" },
    { key: "done", label: f.doneBar, color: "var(--fg4)" },
  ];
  const slow: BarLayer[] = [{ key: "p95", label: "P95", color: "var(--series)" }];
  return (
    <>
      <ChartCard
        className="c4 ai-fig"
        title={f.tokens}
        sub={heavy && <UiLink href={paths.aiCall(heavy.traceId, heavy.spanId, heavy.use.service)}>{fill(f.heaviest, { n: compactNumber(heavy.tokens), use: fullLabelOf(heavy.use) })}</UiLink>}
        value={compactNumber(s.tokens.total)}
        unit={f.tokensUnit}
      >
        <StackedBars {...chart} label={f.tokens} points={uses.buckets.map((b) => ({ cacheRead: b.cacheRead, inputNew: b.inputNew, output: b.output }))} layers={tokens} format={compactNumber} />
        <Legend layers={tokens} />
      </ChartCard>
      <ChartCard className="c4 ai-fig" title={f.failed} sub={fill(f.failedNote, { calls: s.calls, services: s.services, uses: s.uses })} value={s.errors} unit={f.timesUnit}>
        <StackedBars {...chart} label={f.failed} points={uses.buckets.map((b) => ({ failed: b.failed, done: b.calls - b.failed }))} layers={outcomes} format={String} />
        <Legend layers={outcomes} />
      </ChartCard>
      <ChartCard className="c4 ai-fig" title={f.slow} sub={s.p50Ms == null ? "" : fill(f.slowNote, { p50: duration(s.p50Ms) })} value={s.p95Ms == null ? "—" : duration(s.p95Ms)} unit="P95">
        <StackedBars {...chart} label={f.slow} points={uses.buckets.map((b) => ({ p95: b.p95Ms ?? 0 }))} layers={slow} format={(ms) => (ms > 0 ? duration(ms) : "—")} />
      </ChartCard>
    </>
  );
}

export function DailyTokens({ uses }: { uses: GenAIUses }) {
  const { a, fullLabelOf } = useGenAIText();
  const daily = uses.daily;
  const layers: BarLayer[] = daily.series.map((ser, k) => ({ key: `s${k}`, label: fullLabelOf(ser.use), color: SERIES_COLORS[k % SERIES_COLORS.length] }));
  return (
    <ChartCard className="c5" title={a.daily.title} sub={a.daily.sub}>
      <StackedBars
        label={a.daily.title}
        empty={a.daily.empty}
        times={daily.days}
        points={daily.series.length === 0 ? [] : daily.days.map((_, i) => Object.fromEntries(daily.series.map((ser, k) => [`s${k}`, ser.tokens[i] ?? 0])))}
        layers={layers}
        format={compactNumber}
        tickLabel={(day) => day.slice(5)}
      />
      <Legend layers={layers} />
    </ChartCard>
  );
}
