"use client";

/**
 * 事件一开自动写的初步看法：最可能是什么（或还看不出）、为什么这么看、还差什么没查，写明没有查证过。
 * 以前存的没有结构，只有一大段原文：收起来，点开才看
 */
import type { IncidentInvestigation } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { Markdown } from "@/ui/ask/Markdown";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";

export function QuickLook({ look, now }: { look: NonNullable<IncidentInvestigation["quickLook"]>; now: Date }) {
  const { t } = useI18n();
  const m = t.ui.incidentPage.quickLook;
  return (
    <dl className="if-why">
      <dt>{m.title}</dt>
      <dd className="sub">
        {look.verdict === "" ? (
          <details className="ed-more">
            <summary>{m.old}</summary>
            <div className="ans"><Markdown text={look.text} /></div>
          </details>
        ) : (
          <>
            <b className="if-line">{look.verdict === "likely" ? fill(m.likely, { s: look.likely }) : m.unclear}</b>
            {look.basis.map((line) => <span key={line} className="if-line">{line}</span>)}
            {look.missing && <span className="if-line mut">{fill(m.missing, { s: look.missing })}</span>}
          </>
        )}
        <span className="if-line xs mut2">{fill(m.note, { time: shortDateTime(look.at, now) })}</span>
      </dd>
    </dl>
  );
}
