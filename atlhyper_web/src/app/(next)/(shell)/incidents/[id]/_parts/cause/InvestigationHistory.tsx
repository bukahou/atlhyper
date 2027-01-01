"use client";

/**
 * 以前的几次深度分析（新的在前）：时间、谁发起（自动的写「自动调查」）、带的说明、当时的原因与把握
 * （分两栏的只给一句、写明是根本原因还是直接原因，把握说的就是那一句）。默认收起。
 */
import type { IncidentInvestigation } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { leadText } from "@/lib/incident/cause";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";

export function InvestigationHistory({ history }: { history: IncidentInvestigation["history"] }) {
  const { t } = useI18n();
  const s = t.ui.incidents.investigation;
  const now = useNow(60_000);
  if (history.length === 0) return null;
  return (
    <details className="inv-steps">
      <summary>{fill(s.history, { n: history.length })}</summary>
      <ol>
        {history.map((h) => (
          <li key={h.reportId}>
            <span className="xs mut2">
              {shortDateTime(h.startedAt, now)} · {h.requestedBy ? fill(s.historyBy, { who: h.requestedBy }) : s.historyAuto}
            </span>
            <b>{h.lead ? leadText(h.lead, t.ui.incidentPage.cause.lead) : h.rootCause}</b>
            {h.structured ? <span className="xs mut2"> · {fill(s.confidence, { pct: Math.round((h.lead ?? h).confidence * 100) })}</span> : <span className="xs mut2"> · {s.historyLegacy}</span>}
            {h.outdated && <span className="xs mut2"> · {s.historyOutdated[h.outdated]}</span>}
            {h.note && <small>{fill(s.historyNote, { note: h.note })}</small>}
          </li>
        ))}
      </ol>
    </details>
  );
}
