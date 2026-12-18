"use client";

/**
 * 以前出过类似的：同一主体在这起之前出过几起、平均持续多久、最近几起（后端算好；读不到时说读不到，不说成没出过）。
 */
import type { IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { durationLabel } from "@/ui/incidents/format";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { UiLink } from "@/ui/primitives/basic";
import { Card, Empty } from "@/ui/primitives/layout";
import { paths } from "@/ui/paths";

export function IncidentSimilarCard({ detail }: { detail: IncidentDetail }) {
  const { t } = useI18n();
  const s = t.ui.incidents.similar;
  const sev = t.aiops.severityLevel as Record<string, string>;
  const now = useNow(60_000);
  const x = detail.similar;
  return (
    <Card title={s.title} aside={x ? <span>{fill(s.aside, { days: x.windowDays })}</span> : undefined} className="c5">
      {x === null ? (
        <Empty>{s.unavailable}</Empty>
      ) : x.count === 0 ? (
        <Empty>{fill(s.none, { days: x.windowDays })}</Empty>
      ) : (
        <>
          <p className="sm">
            {x.medianDurationS === null
              ? fill(s.summaryOne, { max: durationLabel(x.maxDurationS, t.ui.incidents.duration) })
              : fill(s.summary, { count: x.count, median: durationLabel(x.medianDurationS, t.ui.incidents.duration), max: durationLabel(x.maxDurationS, t.ui.incidents.duration) })}
          </p>
          {x.recent.map((r) => (
            <div key={r.id} className="dep">
              <UiLink href={paths.incident(r.id)} className="mono">{shortDateTime(r.startedAt, now)}</UiLink>
              <span>{sev[r.severity] ?? r.severity}</span>
              <em>{r.endUnknown ? t.ui.incidents.table.endUnknown : durationLabel(r.durationS, t.ui.incidents.duration)}</em>
            </div>
          ))}
        </>
      )}
    </Card>
  );
}
