"use client";

/**
 * 事件页顶上的四个数（都由后端给）：进行中、最近 7 天（严重的从哪一级算起由后端给）、平均恢复时间（附算了几起与上一周的）、最常出事的主体。
 */
import type { IncidentsOverview } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { durationLabel } from "@/ui/incidents/format";
import { Stat } from "@/ui/primitives/layout";
import { PendingStats } from "@/ui/states/PendingStats";

export function IncidentStats({ data, failed = false }: { data?: IncidentsOverview; failed?: boolean }) {
  const { t } = useI18n();
  const inc = t.ui.incidents;
  const s = inc.stats;
  if (!data) return <PendingStats labels={[s.active, s.last7d, s.mttr, s.top]} failed={failed} />;
  const span = (v: number | null) => (v === null ? null : durationLabel(v, inc.duration));
  const mttr = span(data.mttrSeconds);
  const prev = span(data.mttrPrevWeekSeconds);
  const counted = data.mttr.closed + data.mttr.recovering;
  const top = data.recurring[0];
  const mttrNote = [fill(s.mttrBasis, { n: counted, recovering: data.mttr.recovering }), prev === null ? "" : fill(s.mttrPrev, { d: prev })].filter(Boolean).join(" · ");
  return (
    <>
      <Stat label={s.active} value={String(data.active)} unit={s.unit} note={data.activeFirst?.subjectName ?? s.activeNone} tone={data.active > 0 ? "crit" : undefined} />
      <Stat label={s.last7d} value={String(data.last7d)} unit={s.unit} note={fill(s.severe, { sev: inc.severity[data.severeFrom] ?? data.severeFrom, n: data.last7dSevere })} />
      <Stat label={s.mttr} value={mttr ?? s.none} note={mttr === null ? s.mttrNone : mttrNote} />
      <Stat label={s.top} value={top ? top.name : s.none} note={top ? fill(s.topNote, { n: top.count }) : ""} />
    </>
  );
}
