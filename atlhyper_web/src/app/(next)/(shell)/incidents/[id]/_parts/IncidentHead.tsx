"use client";

/**
 * 页头：严重度与状态，标题就是「出了什么事」；下面一行写几点到几点、坏了多久、影响多大、牵连谁、同一时刻有没有节点断过网、谁在处理。
 * 右边是处理人的几个动作与「问 AtlHyper」。起止取真的坏着的那一段（与「怎么传开的」同一份），没取到时用事件记下的
 */
import { subjectRef } from "@/ui/identity/subject-ref";
import { ObjectTile } from "@/ui/identity/ObjectTile";
import { subjectNameOf } from "@/lib/incident/object-name";
import type { IncidentChain, IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { factsOf } from "@/lib/incident/facts";
import { rowText } from "@/lib/incident/list-row";
import { incidentTones } from "@/lib/incident/expected";
import { AskButton } from "@/ui/ask/AskButton";
import { setAskDraft } from "@/ui/ask/pending";
import { fill } from "@/lib/format/template";
import { incidentStateText, isActive, isPlanned, severityStrong } from "@/lib/incident/format";
import { useWhatTexts } from "@/ui/incidents/useWhat";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { Tag } from "@/ui/primitives/basic";
import { OwnerActs, OwnerText } from "@/ui/incidents/OwnerActs";

/** 从多少慢到多少，标题里已经写了 */
const LATENCY = "incident.impact_latency";

export function IncidentHead({ x, chain, now }: { x: IncidentDetail; chain: IncidentChain | undefined; now: Date }) {
  const { t } = useI18n();
  const s = t.ui.incidents;
  const phrase = usePhraseText();
  const texts = useWhatTexts();
  const tone = incidentTones(x);
  // 真的好了的用绿的；失联关闭、当作新的平时的不是
  const over = !isActive(x.state) && !x.endUnknown && x.closeReason !== "new_usual";
  const said = rowText({ ...x, impacted: [] }, isActive(x.state) && !x.clearing, texts);
  const facts = factsOf(x, now, { names: t.ui.what, copy: t.ui.glance.facts, duration: s.duration, endUnknown: t.ui.incidentPage.span.unknownEnd });
  const type = [s.subjectType[x.subjectType] ?? x.subjectType, x.subjectNamespace].filter(Boolean).join(" · ");
  return (
    <header className="ph c12 g-head">
      <div>
        <div className="row wrap">
          <Tag tone={tone.severity} strong={severityStrong(x.severity)}>{s.severity[x.severity] ?? x.severity}</Tag>
          <Tag tone={over ? "ok" : tone.state}>{x.clearing ? s.stateClearing : incidentStateText(x, s, t.ui.incidentPage.newUsual.inList.state)}</Tag>
          {isPlanned(x) && <Tag tone="acc">{t.ui.expected.tag}</Tag>}
        </div>
        <h1><ObjectTile {...subjectRef(x)} />{said.title}</h1>
        <p className="g-facts">
          {[...facts.times, ...said.notes, ...(chain?.brief.impact.filter((p) => p.code !== LATENCY).map(phrase) ?? []), facts.dragged, ...(chain?.brief.nearby.map(phrase) ?? [])].filter(Boolean).map((f) => <span key={f}>{f}</span>)}
          <span><OwnerText x={x} /></span>
          <span className="mut2">{type}</span>
        </p>
      </div>
      <span className="row wrap">
        <OwnerActs incidentId={x.id} actions={x.ownerActions} ownerVersion={x.ownerVersion} />
        <AskButton onClick={() => setAskDraft(fill(s.investigation.followUpQ, { id: x.id, subject: subjectNameOf(x, t.ui.what) }))}>{t.ui.incidentPage.ask}</AskButton>
      </span>
    </header>
  );
}
