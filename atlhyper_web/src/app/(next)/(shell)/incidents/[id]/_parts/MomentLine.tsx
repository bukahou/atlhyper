"use client";

/** 来龙去脉：几个时刻按先后排成一条线（与错误详情页同一种画法）；不到两个时刻不画 */
import { useI18n } from "@/i18n/context";
import { type IncidentMoment, momentRows } from "@/lib/incident/page";

export function MomentLine({ moments, planned, now }: { moments: IncidentMoment[] | undefined; planned: boolean; now: Date }) {
  const { t } = useI18n();
  const rows = momentRows(moments, planned, t.ui.incidentPage.moments, now);
  if (rows.length === 0) return null;
  return (
    <ol className="ed-line">
      {rows.map((m) => (
        <li key={`${m.kind}-${m.time}`} className={m.tone || undefined}>
          <b>{m.time}</b>
          {m.label}
          {m.url && <> <a className="mono ed-link" href={m.url} target="_blank" rel="noreferrer">{m.ref}</a></>}
        </li>
      ))}
    </ol>
  );
}
