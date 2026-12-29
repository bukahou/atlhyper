"use client";

/**
 * 链路页顶上的四个数：请求数、出错占比、P95、最慢的一段（都由后端给）。
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { TraceOverview } from "@/api/observe-apm";
import { useI18n } from "@/i18n/context";
import { grouped, msText, percentText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { Stat } from "@/ui/primitives/layout";
import { samplingText } from "@/ui/services/sampling";
import { PendingStats } from "@/ui/states/PendingStats";

export function TraceStats({ query }: { query: UseQueryResult<TraceOverview> }) {
  const { t } = useI18n();
  const s = t.ui.traces.stats;
  const units = t.ui.services.units;
  const o = query.data;
  if (!o) return <PendingStats labels={[s.requests, s.error, s.p95, s.slowest]} error={query.error} />;
  const note = o ? fill(s.window, { service: o.service }) : "";
  const p95 = o ? msText(o.p95Ms, units) : "—";
  const [p95Value, ...p95Unit] = p95.split(" ");
  return (
    <>
      <Stat label={s.requests} value={o ? grouped(o.requests) : "—"} unit={s.requestsUnit} note={samplingText(o.sampling, t.ui.services.sampling, "tag") || note} />
      <Stat label={s.error} value={o ? percentText(o.errorPct, 2) : "—"} unit="%" note={note} tone={o && o.errorPct > 0 ? "warn" : undefined} />
      <Stat label={s.p95} value={p95Value} unit={p95Unit.join(" ")} note={note} />
      <Stat label={s.slowest} value={o?.slowest ? o.slowest.name : s.noSlowest} note={o?.slowest ? fill(s.slowestNote, { pct: Math.round(o.slowest.sharePct) }) : ""} />
    </>
  );
}
