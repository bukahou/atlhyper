"use client";

/**
 * AI 应用页上半部分：那句结论、四个数、每个时段的 token（输入分来自缓存与新的）、最近 7 天每天的 token（按用途），两张图下面各有图例。
 * 数全部来自后端（汇总、分桶、出错原因都已算好），这里只排版。
 */
import type { GenAIUses } from "@/api/genai";
import { StackedBars } from "@/ui/charts/StackedBars";
import { compactNumber } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { Stat } from "@/ui/primitives/layout";
import { ChartCard } from "@/ui/charts/TimeChart";
import { InsightView } from "@/ui/insight/InsightLine";
import { useGenAIText } from "./text";

/** 每天的图按用途上色（用途超过 8 种时后端已合成「其它」） */
const SERIES_COLORS = ["var(--series)", "var(--s2)", "var(--s3)", "var(--accent)", "var(--accent2)", "var(--warn)", "var(--ok)", "var(--fg3)", "var(--fg4)"];

type Layer = { key: string; label: string; color: string };

/** 图下面的图例：每种颜色是什么（与图用同一份 layers） */
function Legend({ layers }: { layers: Layer[] }) {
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

export function UsesOverview({ uses }: { uses: GenAIUses }) {
  const { a, fullLabelOf, reason } = useGenAIText();
  const s = uses.summary;
  const heavy = s.heaviest;
  const topReason = uses.errorReasons[0];
  const daily = uses.daily;
  const bucketLayers: Layer[] = [
    { key: "cacheRead", label: a.buckets.cacheRead, color: "color-mix(in srgb, var(--series) 45%, transparent)" },
    { key: "inputNew", label: a.buckets.inputNew, color: "var(--series)" },
    { key: "output", label: a.buckets.output, color: "var(--s2)" },
  ];
  const dailyLayers: Layer[] = daily.series.map((ser, k) => ({ key: `s${k}`, label: fullLabelOf(ser.use), color: SERIES_COLORS[k % SERIES_COLORS.length] }));
  return (
    <>
      {/* 那句结论与「看这一次」由后端给 */}
      <InsightView insight={uses.insight} />
      <Stat label={a.stats.calls} value={s.calls} unit={a.stats.callsUnit} note={fill(a.stats.callsNote, { services: s.services, uses: s.uses })} />
      <Stat label={a.stats.tokens} value={compactNumber(s.tokens.total)} note={a.stats.tokensNote} />
      <Stat label={a.stats.heaviest} value={heavy ? compactNumber(heavy.tokens) : "—"} unit={heavy ? "token" : undefined} note={heavy ? fullLabelOf(heavy.use) : a.stats.heaviestNone} />
      <Stat
        label={a.stats.errors}
        value={s.errors}
        unit={a.stats.errorsUnit}
        tone={s.errors > 0 ? "warn" : undefined}
        note={s.errors > 0 && topReason ? reason(topReason.code) : a.stats.errorsNone}
      />
      <ChartCard className="c6" title={a.buckets.title} sub={a.buckets.sub}>
        <StackedBars
          label={a.buckets.title}
          empty={a.buckets.empty}
          times={uses.buckets.map((b) => b.at)}
          points={s.calls === 0 ? [] : uses.buckets.map((b) => ({ cacheRead: b.cacheRead, inputNew: b.inputNew, output: b.output }))}
          layers={bucketLayers}
          format={compactNumber}
          tickLabel={uses.bucketSeconds >= 86400 ? (at) => at.slice(5, 10) : undefined}
        />
        <Legend layers={bucketLayers} />
      </ChartCard>
      <ChartCard className="c6" title={a.daily.title} sub={a.daily.sub}>
        <StackedBars
          label={a.daily.title}
          empty={a.daily.empty}
          times={daily.days}
          points={daily.series.length === 0 ? [] : daily.days.map((_, i) => Object.fromEntries(daily.series.map((ser, k) => [`s${k}`, ser.tokens[i] ?? 0])))}
          layers={dailyLayers}
          format={compactNumber}
          tickLabel={(day) => day.slice(5)}
        />
        <Legend layers={dailyLayers} />
      </ChartCard>
    </>
  );
}
