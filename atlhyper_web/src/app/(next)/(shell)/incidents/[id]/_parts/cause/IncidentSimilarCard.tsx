"use client";

/**
 * 以前出过类似的：同一主体在这起之前出过几起、一般持续多久、最近几起（后端算好；读不到时说读不到，不说成没出过）。
 * 失联关闭的不知道何时结束，不进一般与最长（后端已排除并给出几起），这里按后端给的数选说法。
 */
import type { IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { durationLabel } from "@/lib/incident/format";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { UiLink } from "@/ui/primitives/basic";
import { Empty } from "@/ui/primitives/layout";
import { Fold } from "../Fold";
import { paths } from "@/lib/paths";

export function IncidentSimilarCard({ detail }: { detail: IncidentDetail }) {
  const { t } = useI18n();
  const s = t.ui.incidents.similar;
  const sev = t.aiops.severityLevel as Record<string, string>;
  const now = useNow(60_000);
  const x = detail.similar;
  return (
    <Fold title={s.title} aside={x ? <span>{fill(s.aside, { days: x.windowDays })}{x.count > 0 && ` · ${x.count}`}</span> : undefined}>
      {x === null ? (
        <Empty>{s.unavailable}</Empty>
      ) : x.count === 0 ? (
        <Empty>{fill(s.none, { days: x.windowDays })}</Empty>
      ) : (
        <div className="card-bd">
          <p className="sm">{summaryText(x, s, (sec) => durationLabel(sec, t.ui.incidents.duration))}</p>
          {x.recent.map((r) => (
            <div key={r.id} className="dep">
              <UiLink href={paths.incident(r.id)} className="mono">{shortDateTime(r.startedAt, now)}</UiLink>
              <span>{sev[r.severity] ?? r.severity}</span>
              <em>{r.endUnknown ? t.ui.incidents.table.endUnknown : durationLabel(r.durationS, t.ui.incidents.duration)}</em>
            </div>
          ))}
        </div>
      )}
    </Fold>
  );
}

type Similar = NonNullable<IncidentDetail["similar"]>;
type SimilarTexts = { summary: string; summaryOne: string; summaryLost: string; summaryOneLost: string; summaryAllLost: string };

/** 卡片顶上那一句：能算时长的有几起、排除了几起失联关闭的都由后端给 */
export function summaryText(x: Similar, s: SimilarTexts, dur: (sec: number) => string): string {
  const lost = x.lostCount > 0;
  if (x.measuredCount === 0) return fill(s.summaryAllLost, { count: x.count });
  if (x.medianDurationS === null) return lost ? fill(s.summaryOneLost, { count: x.count, lost: x.lostCount, max: dur(x.maxDurationS) }) : fill(s.summaryOne, { max: dur(x.maxDurationS) });
  const args = { count: x.count, lost: x.lostCount, median: dur(x.medianDurationS), max: dur(x.maxDurationS) };
  return fill(lost ? s.summaryLost : s.summary, args);
}
