"use client";

/**
 * 事件页顶上的四个数（都由后端给）：进行中、最近 7 天（严重的从哪一级算起由后端给；计划内的中断不在里面，另写有几起）、平均恢复时间（首次异常到最终回落；附算了几起、
 * 同一批出问题的几段相加的平均、失联关闭没算的几起与上一周的）、最常出事的主体。
 */
import { subjectNameOf } from "@/lib/incident/object-name";
import type { IncidentsOverview } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { last7dNoteText } from "@/lib/incident/expected";
import { fill } from "@/lib/format/template";
import { durationLabel } from "@/ui/incidents/format";
import { Stat } from "@/ui/primitives/layout";
import { PendingStats } from "@/ui/states/PendingStats";

export function IncidentStats({ data, error }: { data?: IncidentsOverview; error?: unknown }) {
  const { t } = useI18n();
  const inc = t.ui.incidents;
  const s = inc.stats;
  if (!data) return <PendingStats labels={[s.active, s.last7d, s.mttr, s.top]} error={error} />;
  const span = (v: number | null) => (v === null ? null : durationLabel(v, inc.duration));
  const mttr = span(data.mttrSeconds);
  const prev = span(data.mttrPrevWeekSeconds);
  const active = span(data.activeMeanSeconds);
  const counted = data.mttr.closed + data.mttr.recovering;
  const top = data.recurring[0];
  // 失联关闭的后端不算进平均（关闭不等于恢复），单列几起
  const lost = data.mttr.lost > 0 ? fill(s.mttrLost, { n: data.mttr.lost }) : "";
  const newUsual = data.mttr.newUsual > 0 ? fill(t.ui.incidentPage.newUsual.inList.mttr, { n: data.mttr.newUsual }) : "";
  const mttrNote = (
    mttr === null
      ? [s.mttrNone, lost, newUsual]
      : [fill(s.mttrBasis, { n: counted, recovering: data.mttr.recovering }), active === null ? "" : fill(s.mttrActive, { d: active }), lost, newUsual, prev === null ? "" : fill(s.mttrPrev, { d: prev })]
  )
    .filter(Boolean)
    .join(" · ");
  return (
    <>
      <Stat label={s.active} value={String(data.active)} unit={s.unit} note={data.activeFirst ? subjectNameOf(data.activeFirst, t.ui.what) : s.activeNone} tone={data.active > 0 ? "crit" : undefined} />
      <Stat label={s.last7d} value={String(data.last7d)} unit={s.unit} note={last7dNoteText(data, { severe: s.severe, severity: inc.severity }, t.ui.expected)} />
      <Stat label={s.mttr} value={mttr ?? s.none} note={mttrNote} />
      <Stat label={s.top} value={top ? top.name : s.none} note={top ? fill(s.topNote, { n: top.count }) : ""} />
    </>
  );
}
