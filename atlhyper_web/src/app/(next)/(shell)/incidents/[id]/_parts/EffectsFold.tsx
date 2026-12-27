"use client";

/** 收起的「影响范围」：影响、被连带的、来源（条件 / 自带检测）、盯着的错误、计划内的那次发布、同时出问题的、前后相接的几起；下面是归到它下面的与同一组的 */
import { subjectNameOf } from "@/lib/incident/object-name";
import type { ReactNode } from "react";
import type { ConditionTargetView, IncidentChain, IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { labelText } from "@/lib/incident/affected";
import { coGroupTitle } from "@/lib/incident/cogroup";
import { neighborLines } from "@/lib/incident/neighbors";
import { headlineSentence, impactLine, peakText } from "@/lib/incident/view-format";
import { fill } from "@/ui/format/template";
import { useReasonTexts } from "@/ui/incidents/reason-texts";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { paths } from "@/ui/paths";
import { UiLink } from "@/ui/primitives/basic";
import { COGROUP_ANCHOR } from "./IncidentCoGroupCard";
import { AFFECTED_ANCHOR, IMPACTED_ANCHOR } from "./IncidentLinksCard";
import { Fold } from "./Fold";
import { IncidentCoGroupCard } from "./IncidentCoGroupCard";
import { IncidentLinksCard } from "./IncidentLinksCard";
import { IncidentMembersCard } from "./IncidentMembersCard";
import { ViewErrorButton } from "./ViewErrorButton";
import { NeedText } from "@/ui/states/Locked";

type Copy = ReturnType<typeof useI18n>["t"];

/** 被连带的先列几个名字，其余到下面看 */
const AFFECTED_MAX = 3;

export function EffectsFold({ x, chain, now }: { x: IncidentDetail; chain: IncidentChain | undefined; now: Date }) {
  const { t } = useI18n();
  const side = t.ui.incidentPage.side;
  const s = t.ui.incidents;
  const d = t.aiops.detail;
  const phrase = usePhraseText();
  const reasonTexts = useReasonTexts();
  const near = neighborLines(x, d, s.duration, now);
  const sentence = headlineSentence({ verdict: x.verdict, subjectTypeLabel: s.subjectType[x.subjectType] ?? x.subjectType, reasonTexts }, d);
  const release = x.expectedRelease;
  const rows: [string, ReactNode][] = [
    [side.impact, <Impact key="i" lines={chain?.brief.impact.map(phrase) ?? []} rest={[sentence, impactLine(x.impact, peakText(x, s.severity[x.severity] ?? x.severity, d), d)]} />],
    [side.affected, affected(x, t, side.affectedAll)],
    [side.release, release?.to && <span className="mono">{`${release.from || "—"} → ${release.to}`}</span>],
    [side.source, source(x, t)],
    [side.error, x.conditionTarget?.kind === "error_group" && <Watching incidentId={x.id} target={x.conditionTarget} />],
    [side.group, x.coGroup && <a className="ed-link if-wrap" href={`#${COGROUP_ANCHOR}`}>{coGroupTitle(x.coGroup, s.coGroup)} · {x.coGroup.members.length}</a>],
    [side.previous, near.previous && <>{near.previous.text} <UiLink className="ed-link" href={paths.incident(near.previous.id)}>{d.previousIncident.view}</UiLink></>],
    [side.next, near.next && <>{near.next.text} <UiLink className="ed-link" href={paths.incident(near.next.id)}>{d.nextIncident.view}</UiLink></>],
  ];
  return (
    <Fold title={t.ui.glance.folds.effects} aside={<span>{t.ui.glance.folds.effectsAside}</span>}>
    <dl className="ed-kv g-kv">
      {rows.map(([label, value]) => value && (
        <div key={label}>
          <dt>{label}</dt>
          <dd>{value}</dd>
        </div>
      ))}
    </dl>
      <IncidentLinksCard detail={x} />
      <IncidentCoGroupCard detail={x} />
      <IncidentMembersCard detail={x} />
    </Fold>
  );
}

function Impact({ lines, rest }: { lines: string[]; rest: string[] }) {
  return (
    <>
      {lines.map((l) => <span key={l} className="if-line">{l}</span>)}
      {rest.filter(Boolean).map((l) => <span key={l} className={lines.length > 0 ? "if-line mut2 sm" : "if-line"}>{l}</span>)}
    </>
  );
}

/** 归到它下面的事件与自己没开事件的对象：先列几个名字，点到下面看全部；没取到调用数据照实写 */
function affected(x: IncidentDetail, t: Copy, all: string): ReactNode {
  const g = t.aiops.grouping;
  const links = x.impacted.map((l) => ({ key: l.incidentId, name: subjectNameOf(l, t.ui.what), href: paths.incident(l.incidentId) }));
  const objects = x.impacts.map((a) => ({ key: a.entityKey, name: labelText(a.name, a.environment, g), href: "" }));
  const list = [...links, ...objects];
  if (list.length === 0) return x.impactsStatus === "no_data" ? <span className="mut2">{g.affectedNoData}</span> : null;
  return (
    <>
      {list.slice(0, AFFECTED_MAX).map((o) => <span key={o.key} className="if-line mono">{o.href ? <UiLink href={o.href}>{o.name}</UiLink> : o.name}</span>)}
      <a className="ed-link" href={`#${links.length > 0 ? IMPACTED_ANCHOR : AFFECTED_ANCHOR}`}>{all} · {list.length}</a>
    </>
  );
}

/** 条件或自带检测开的：哪一条，去通知设置看 */
function source(x: IncidentDetail, t: Copy): ReactNode {
  const s = t.ui.incidents;
  if (x.source === "condition") {
    return (
      <>
        {x.conditionHidden ? <NeedText need="notify.manage" text={s.fromHiddenCondition} /> : x.conditionName ? fill(s.fromCondition, { name: x.conditionName }) : s.fromDeletedCondition}{" "}
        {!x.conditionHidden && <UiLink className="ed-link" href={paths.notify("cond")}>{s.viewConditions}</UiLink>}
      </>
    );
  }
  if (x.source !== "detector" || !x.detector) return null;
  return (
    <>
      {fill(s.fromDetector, { name: t.ui.notify.cond.builtin.names[x.detector.key] ?? x.detector.key, host: x.detector.target })}{" "}
      <UiLink className="ed-link" href={paths.notify("cond")}>{s.viewDetectors}</UiLink>
    </>
  );
}

/** 条件盯的那一种错误（类型 · 出错的操作；调用别人出的错且没有权限看路径时写「调用别人出的错」） */
function Watching({ incidentId, target }: { incidentId: string; target: ConditionTargetView }) {
  const { t } = useI18n();
  const s = t.ui.incidents;
  const g = target.errorGroup;
  const what = g ? [g.type, g.operationHidden ? s.watchingCallHidden : g.operation].filter(Boolean).join(" · ") || target.name : "";
  return (
    <>
      <span className="if-line">{g ? fill(s.watching, { what, service: [g.namespace, g.service].filter(Boolean).join("/") }) : fill(s.watchingUnknownError, { fingerprint: target.name })}</span>
      {g?.regrouped && <span className="if-line t-warn sm">{s.watchingRegrouped}</span>}
      <span className="if-line mut2 sm">{s.watchingBasis}</span>
      <ViewErrorButton incidentId={incidentId} fingerprint={target.name} />
    </>
  );
}
