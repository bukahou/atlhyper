"use client";

/**
 * 页头：名字、严重度、状态；一行写什么类型 · 哪个命名空间 · 什么问题 · 几点开始、多久；右边是处理人的几个动作与「问 AtlHyper」。
 */
import type { IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { incidentTones } from "@/lib/incident/expected";
import { spanLine } from "@/lib/incident/page";
import { saysNotReady, signalLabel, signalReasonText } from "@/lib/incident/view-format";
import { setAskDraft } from "@/ui/ask/pending";
import type { IncidentSignal } from "@/types/incident-view";
import { AskButton } from "@/ui/ask/AskButton";
import { fill } from "@/ui/format/template";
import { incidentStateText, isPlanned } from "@/ui/incidents/format";
import { useReasonTexts } from "@/ui/incidents/reason-texts";
import { Pill, Tag } from "@/ui/primitives/basic";
import { OwnerActs } from "./OwnerActs";

export function IncidentHead({ x, now }: { x: IncidentDetail; now: Date }) {
  const { t } = useI18n();
  const s = t.ui.incidents;
  const reasonTexts = useReasonTexts();
  const tone = incidentTones(x);
  const signal = x.verdict.signal as IncidentSignal | undefined;
  const reason = x.verdict.reason;
  // 告警条件的「原因」就是它盯的指标，单说指标名；别的信号写信号名与原因
  const why = signal && reason ? signalReasonText(signal, reason, reasonTexts) : "";
  const problem = signal === "alert_condition" && why ? why : signal ? [signalLabel(signal, reason, t.aiops.detail.signalName), saysNotReady(signal, reason) ? "" : why].filter(Boolean).join(" · ") : "";
  const line = [s.subjectType[x.subjectType] ?? x.subjectType, x.subjectNamespace, problem, spanLine(x, t.ui.incidentPage.span, s.duration, now)];
  return (
    <header className="ph c12">
      <div>
        <h1 className="row wrap">
          <span className="mono brk">{x.subjectName}</span>
          <Pill tone={tone.severity} pulse={tone.hot}>{s.severity[x.severity] ?? x.severity}</Pill>
          <Tag tone={tone.state}>{x.clearing ? s.stateClearing : incidentStateText(x, s, t.ui.incidentPage.newUsual.inList.state)}</Tag>
          {isPlanned(x) && <Tag tone="acc">{t.ui.expected.tag}</Tag>}
        </h1>
        <p>{line.filter(Boolean).join(" · ")}</p>
      </div>
      <span className="row wrap">
        <OwnerActs incidentId={x.id} actions={x.ownerActions} ownerVersion={x.ownerVersion} />
        <AskButton onClick={() => setAskDraft(fill(s.investigation.followUpQ, { id: x.id, subject: x.subjectName }))}>{t.ui.incidentPage.ask}</AskButton>
      </span>
    </header>
  );
}
