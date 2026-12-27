"use client";

/**
 * 还没有结论的主卡：排着队等着查（可以现在就查）、正在查（查到哪一步）、没查完（为什么、每次交了什么被退回）、没查过（额度用完、调查在同一组的代表那一起时照实写）；
 * 自动写过初步看法的先给它看；都写到现在知道的；开始前不久有发布的点名那一次，不想等先看它
 */
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { IncidentChain, IncidentDetail, IncidentInvestigation } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { aiCodeMessage } from "@/lib/ai-error";
import { budgetSkipText } from "@/lib/incident/budget-skip";
import { coGroupLines } from "@/lib/incident/cogroup";
import { rowText } from "@/lib/incident/list-row";
import { headlineSentence } from "@/lib/incident/view-format";
import { triggerAnalysisMutation } from "@/queries/aiops-ai";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { delayLabel, isActive, isPlanned } from "@/ui/incidents/format";
import { investigationFailureReason } from "@/ui/incidents/investigation-failure";
import { useReasonTexts } from "@/ui/incidents/reason-texts";
import { useWhatTexts } from "@/ui/incidents/useWhat";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { paths } from "@/ui/paths";
import { Btn, UiLink } from "@/ui/primitives/basic";
import { InvestigationHistory } from "./InvestigationHistory";
import { InvestigationSteps } from "./InvestigationSteps";
import { MomentLine } from "./MomentLine";
import { Requester } from "./InvestigationProcess";
import { ReinvestigateButton } from "./ReinvestigateButton";
import { RejectedPoints } from "./RejectedPoints";

export function PendingBody({ x, inv, chain, now }: { x: IncidentDetail; inv: IncidentInvestigation; chain: IncidentChain | undefined; now: Date }) {
  const { t } = useI18n();
  const m = t.ui.incidentPage.main;
  const s = t.ui.incidents.investigation;
  const tick = useNow(5_000);
  const delay = t.ui.incidents.chain.delay;
  const queued = inv.status === "running" && inv.queuedBehind > 0;
  const running = inv.status === "running" && !queued;
  const failed = inv.status === "failed";
  const elapsed = delayLabel(Math.max(0, (tick.getTime() - Date.parse(inv.startedAt)) / 1000), delay);
  return (
    <>
      <div className="if-cause">
        <h2>{queued ? fill(m.queued, { d: elapsed }) : running ? fill(m.running, { d: elapsed }) : failed ? m.failed : inv.quickLook ? m.noneQuick : m.none}</h2>
        {failed && <p className="mut">{fill(s.failed, { reason: investigationFailureReason(inv, s, (code) => aiCodeMessage(code, t.aiops.ai)) })}</p>}
        {queued && <p className="mut">{fill(m.queuedWhy, { n: inv.queuedBehind })}</p>}
        {!running && !queued && !failed && <WhyNone x={x} inv={inv} now={now} />}
        {inv.quickLook && <QuickLook look={inv.quickLook} now={now} />}
        <Known x={x} chain={chain} />
        {running && inv.note && <p className="xs mut2">{fill(s.runningNote, { note: inv.note })}</p>}
        {(running || failed) && <InvestigationSteps steps={inv.steps} open />}
        {failed && <Requester x={inv} />}
        {failed && <RejectedPoints points={inv.rejections} open />}
        <InvestigationHistory history={inv.history} />
        {!running && <MomentLine moments={x.moments} planned={isPlanned(x)} now={now} />}
        {!running && (
          <span className="row wrap">
            <StartInvestigation id={x.id} label={failed ? s.retry : s.start} primary />
            {failed && <ReinvestigateButton id={x.id} maxLength={inv.noteMaxLength} />}
          </span>
        )}
      </div>
      {chain?.brief.suspect && <FirstLook suspect={chain.brief.suspect} window={chain.window} now={now} />}
    </>
  );
}

/** 开始调查（没查过、没查完时；计划内的不自动查，也可以手动查） */
export function StartInvestigation({ id, label, primary = false }: { id: string; label: string; primary?: boolean }) {
  const { t } = useI18n();
  const start = useMutation(triggerAnalysisMutation(id));
  return (
    <Btn small variant={primary ? "primary" : ""} icon="spark" onClick={() => start.mutate(undefined, { onError: () => toast.error(t.ui.incidents.investigation.startFailed) })} disabled={start.isPending}>
      {label}
    </Btn>
  );
}

/** 没查过的原因：同一组里不是代表的，调查在代表那一起；自动调查因额度用完没调用的写哪一项 */
function WhyNone({ x, inv, now }: { x: IncidentDetail; inv: IncidentInvestigation; now: Date }) {
  const { t } = useI18n();
  if (x.coGroup && !x.coGroup.representative) {
    const lines = coGroupLines(x.coGroup, t.ui.incidents.coGroup, t.ui.insight.span);
    return (
      <p className="mut">
        {lines.head} <UiLink href={paths.incident(x.coGroup.id)}>{lines.representative?.name ?? x.coGroup.id}</UiLink>
      </p>
    );
  }
  if (!inv.budgetSkip) return null;
  return <p className="mut">{fill(t.ui.incidents.investigation.noneBudget, { reason: budgetSkipText(inv.budgetSkip, t.aiops.detail, t.ui.ai.roles, (iso) => shortDateTime(iso, now)) })}</p>;
}

/** 事件一开自动写的初步看法：看着像什么原因、出了什么事，写明没有查证过 */
function QuickLook({ look, now }: { look: NonNullable<IncidentInvestigation["quickLook"]>; now: Date }) {
  const { t } = useI18n();
  const m = t.ui.incidentPage.main;
  return (
    <dl className="if-why">
      <dt>{m.quick}</dt>
      <dd className="sub">
        <span className="if-line">{look.cause || look.summary}</span>
        {look.cause && look.summary && <span className="if-line">{look.summary}</span>}
        <span className="if-line xs mut2">{fill(m.quickNote, { time: shortDateTime(look.at, now) })}</span>
      </dd>
    </dl>
  );
}

/** 从多少变到多少、几点开始：标题与下面一行已经写了，这里不用另一个时刻再说一遍 */
const IN_TITLE = /^incident\.known_(latency|error_rate)/;

/** 到现在知道的：出了什么事（与标题同一句），指标从多少变到多少、开始前有没有发布（后端给码） */
function Known({ x, chain }: { x: IncidentDetail; chain: IncidentChain | undefined }) {
  const { t } = useI18n();
  const phrase = usePhraseText();
  const texts = useWhatTexts();
  const reasonTexts = useReasonTexts();
  const said = rowText({ ...x, impacted: [] }, isActive(x.state) && !x.clearing, texts);
  // 什么都没记下的旧事件没有「出了什么事」：照旧按证据写
  const sentence = x.what ? [said.title, ...said.notes].join(" · ") : headlineSentence({ verdict: x.verdict, subjectTypeLabel: t.ui.incidents.subjectType[x.subjectType] ?? x.subjectType, reasonTexts }, t.aiops.detail);
  return (
    <dl className="if-why">
      <dt>{t.ui.incidentPage.main.known}</dt>
      <dd className="sub">
        <span className="if-line">{sentence}</span>
        {chain?.brief.known.filter((p) => !IN_TITLE.test(p.code)).map((p) => <span key={p.code} className="if-line">{phrase(p)}</span>)}
      </dd>
    </dl>
  );
}

function FirstLook({ suspect, window, now }: { suspect: NonNullable<IncidentChain["brief"]["suspect"]>; window: IncidentChain["window"]; now: Date }) {
  const { t } = useI18n();
  const m = t.ui.incidentPage.main;
  return (
    <section className="if-sec">
      <h3>{m.firstLook}</h3>
      <ol className="if-todo">
        <li>
          <div>
            <b>{fill(m.release, { at: shortDateTime(suspect.at, now), d: delayLabel(suspect.beforeSeconds, t.ui.incidents.chain.delay) })}</b>
            {suspect.to && <p className="mono">{fill(m.releaseTags, { name: suspect.name, from: suspect.from || "—", to: suspect.to })}</p>}
            <p>
              <UiLink className="ed-link" href={paths.changes({ from: suspect.at < window.from ? suspect.at : window.from, to: window.to })}>{m.seeChange}</UiLink> · {m.noRollback}
            </p>
          </div>
        </li>
      </ol>
    </section>
  );
}
