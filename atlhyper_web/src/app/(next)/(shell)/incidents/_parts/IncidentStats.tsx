"use client";

/**
 * 事件页顶上的四个数（都由后端给）：进行中、最近 7 天、平均恢复时间（附上一周的）、最常出事的主体。
 */
import type { IncidentsOverview } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { Stat } from "@/ui/primitives/layout";
import { PendingStats } from "@/ui/states/PendingStats";

export function IncidentStats({ data, failed = false }: { data?: IncidentsOverview; failed?: boolean }) {
  const { t } = useI18n();
  const s = t.ui.incidents.stats;
  if (!data) return <PendingStats labels={[s.active, s.last7d, s.mttr, s.top]} failed={failed} />;
  const minutes = (v: number | null | undefined) => (v === null || v === undefined ? null : Math.round(v / 60));
  const mttr = minutes(data?.mttrSeconds);
  const prev = minutes(data?.mttrPrevWeekSeconds);
  const top = data?.recurring[0];
  return (
    <>
      <Stat label={s.active} value={data ? String(data.active) : s.none} unit={s.unit} note={data?.activeFirst?.subjectName ?? s.activeNone} tone={data && data.active > 0 ? "crit" : undefined} />
      <Stat label={s.last7d} value={data ? String(data.last7d) : s.none} unit={s.unit} note={data ? fill(s.severe, { n: data.last7dSevere }) : ""} />
      <Stat label={s.mttr} value={mttr === null ? s.none : String(mttr)} unit={mttr === null ? "" : s.minutes} note={mttr === null ? s.mttrNone : prev === null ? "" : fill(s.mttrPrev, { m: prev })} />
      <Stat label={s.top} value={top ? top.name : s.none} note={top ? fill(s.topNote, { n: top.count }) : ""} />
    </>
  );
}
