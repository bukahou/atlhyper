"use client";

/**
 * 一起事件（/incidents/{id}）：主体与严重度、状态说明（含再出问题算不算同一起）、顶上那句（按后端的主证据与影响数字拼）、影响数字、
 * 归到源头下的组员在顶上那句下面多一行「归到 <源头> 下（经 …）· 看源头」；同组与归并关系两块排在故障链之前；
 * 故障链（点一环看证据）、AtlHyper 的调查、关键证据、成员、时间线。
 */
import { useParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { useI18n } from "@/i18n/context";
import { headlineSentence, impactLine, peakText, verdictMetaParts } from "@/lib/incident/view-format";
import type { ConditionTargetView } from "@/api/aiops";
import { incidentDetailQuery } from "@/queries/aiops";
import { incidentTones } from "@/lib/incident/expected";
import { incidentStateText, isActive, isPlanned } from "@/ui/incidents/format";
import { Btn, Pill, Tag } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { AiLine, Card, Empty, PageHeader } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/ui/paths";
import { IncidentChainCard } from "./_parts/IncidentChainCard";
import { ChainChangesCard } from "./_parts/ChainChangesCard";
import { IncidentEvidenceCard } from "./_parts/IncidentEvidenceCard";
import { InvestigationCard } from "./_parts/InvestigationCard";
import { NextStepsCard } from "./_parts/NextStepsCard";
import { OwnerBar } from "./_parts/OwnerBar";
import { PostmortemCard } from "./_parts/PostmortemCard";
import { ViewErrorButton } from "./_parts/ViewErrorButton";
import { IncidentLinksCard } from "./_parts/IncidentLinksCard";
import { IncidentRootBar } from "./_parts/IncidentRootBar";
import { EvidenceGapsBar } from "./_parts/EvidenceGapsBar";
import { ExpectedBar } from "./_parts/ExpectedBar";
import { IncidentCoGroupCard } from "./_parts/IncidentCoGroupCard";
import { IncidentMembersCard } from "./_parts/IncidentMembersCard";
import { IncidentTimelineCard } from "./_parts/IncidentTimelineCard";
import { IncidentSimilarCard } from "./_parts/IncidentSimilarCard";
import { useReasonTexts } from "@/ui/incidents/reason-texts";
import { neighborLines } from "@/lib/incident/neighbors";
import { observationText, recurRuleText } from "@/lib/incident/round";
import { useNow } from "@/ui/hooks/useNow";

export default function IncidentDetailPage() {
  const { t } = useI18n();
  const s = t.ui.incidents;
  const d = t.aiops.detail;
  const reasonTexts = useReasonTexts();
  const id = decodeURIComponent(useParams<{ id: string }>().id ?? "");
  const query = useQuery(incidentDetailQuery(id));
  const x = query.data;
  const now = useNow(60_000);
  useCrumbs([{ label: s.crumb, href: paths.incidents() }, { label: x?.subjectName ?? id }]);
  const notFound = !x && query.isError && isAxiosError(query.error) && query.error.response?.status === 404;

  if (notFound) {
    return (
      <main className="content">
        <Card className="c12">
          <Empty>{s.detail.notFound}</Empty>
          <div className="card-bd">
            <Btn small href={paths.incidents()}>{s.title}</Btn>
          </div>
        </Card>
      </main>
    );
  }
  if (!x) {
    return (
      <main className="content">
        <Card className="c12">
          <QueryBlock query={query}>{() => null}</QueryBlock>
        </Card>
      </main>
    );
  }
  const live = isActive(x.state);
  const tone = incidentTones(x);
  const typeLabel = s.subjectType[x.subjectType] ?? x.subjectType;
  const sentence = headlineSentence({ verdict: x.verdict, subjectTypeLabel: typeLabel, reasonTexts }, d);
  const neighbors = neighborLines(x, d, s.duration, now);
  return (
    <main className="content">
      <PageHeader
        className="c12"
        title={
          <span className="row wrap">
            <span className="mono">{x.subjectName}</span>
            <Pill tone={tone.severity} pulse={tone.hot}>{s.severity[x.severity] ?? x.severity}</Pill>
            <Tag tone={tone.state}>{x.clearing ? s.stateClearing : incidentStateText(x, s)}</Tag>
            {isPlanned(x) && <Tag tone="acc">{t.ui.expected.tag}</Tag>}
          </span>
        }
        desc={
          <>
            {[typeLabel + (x.subjectNamespace ? ` · ${x.subjectNamespace}` : ""), ...verdictMetaParts(x, d, s.duration, now)].join(" · ")}
            {/* 服务实际恢复：后端按快照给，拿不到写未知；还在异常中不写 */}
            {x.actualRecovery && (
              <small className="mut2" style={{ display: "block" }}>
                {x.actualRecovery.at ? fill(d.actualRecovery, { time: shortDateTime(x.actualRecovery.at, now) }) : d.actualRecoveryUnknown}
              </small>
            )}
            {/* 恢复观察中：观察期与预计关闭时刻由后端给 */}
            {x.observation && <small className="mut2" style={{ display: "block" }}>{observationText(x.observation, d, now)}</small>}
            {/* 再出问题算不算同一起：规则与门槛由后端给 */}
            <small className="mut2" style={{ display: "block" }}>{recurRuleText(x, d, t.ui.insight.span)}</small>
          </>
        }
      />
      <ExpectedBar detail={x} now={now} />
      <EvidenceGapsBar detail={x} now={now} />
      <OwnerBar incidentId={id} owner={x.owner} ownerStatus={x.ownerStatus} planRecovery={x.planRecovery} actions={x.ownerActions} waitingSeconds={x.waitingSeconds} ownerVersion={x.ownerVersion} />
      {x.source === "condition" && (
        <div className="owner-bar c12">
          <Icon name="bell" />
          <span className="grow">{x.conditionHidden ? s.fromHiddenCondition : x.conditionName ? fill(s.fromCondition, { name: x.conditionName }) : s.fromDeletedCondition}</span>
          {!x.conditionHidden && <Btn small href={paths.notify("cond")}>{s.viewConditions}</Btn>}
        </div>
      )}
      {x.conditionTarget?.kind === "error_group" && (
        <div className="owner-bar c12">
          <Icon name="err" />
          <span className="grow">
            {watchingText(x.conditionTarget, s)}
            {x.conditionTarget.errorGroup?.regrouped && <small className="t-warn" style={{ display: "block" }}>{s.watchingRegrouped}</small>}
            <small className="mut2" style={{ display: "block" }}>{s.watchingBasis}</small>
          </span>
          <ViewErrorButton incidentId={id} fingerprint={x.conditionTarget.name} />
        </div>
      )}
      {x.source === "detector" && x.detector && (
        <div className="owner-bar c12">
          <Icon name="bell" />
          <span className="grow">{fill(s.fromDetector, { name: t.ui.notify.cond.builtin.names[x.detector.key] ?? x.detector.key, host: x.detector.target })}</span>
          <Btn small href={paths.notify("cond")}>{s.viewDetectors}</Btn>
        </div>
      )}
      {neighbors.previous && (
        <div className="owner-bar c12">
          <Icon name="clock" />
          <span className="grow">{neighbors.previous.text}</span>
          <Btn small href={paths.incident(neighbors.previous.id)}>{d.previousIncident.view}</Btn>
        </div>
      )}
      {neighbors.next && (
        <div className="owner-bar c12">
          <Icon name="clock" />
          <span className="grow">{neighbors.next.text}</span>
          <Btn small href={paths.incident(neighbors.next.id)}>{d.nextIncident.view}</Btn>
        </div>
      )}
      <AiLine className="c12">
        <b>{d.impact.then}{sentence}</b>
        <span>{impactLine(x.impact, peakText(x, s.severity[x.severity] ?? x.severity, d), d)}</span>
      </AiLine>
      <IncidentRootBar detail={x} />
      <IncidentCoGroupCard detail={x} />
      <IncidentLinksCard detail={x} />
      <IncidentChainCard id={id} />
      <ChainChangesCard id={id} />
      <InvestigationCard id={id} subject={x.subjectName} coGroup={x.coGroup ?? null} />
      <NextStepsCard incidentId={id} recovered={!live} />
      <PostmortemCard incident={{ id, subjectName: x.subjectName, severityLabel: s.severity[x.severity] ?? x.severity, startedAt: x.startedAt, planned: isPlanned(x) }} />
      <IncidentEvidenceCard detail={x} />
      <IncidentSimilarCard detail={x} />
      <IncidentMembersCard detail={x} />
      <IncidentTimelineCard detail={x} />
    </main>
  );
}

/** 条件盯的那一种错误写成一句（类型 · 出错的操作；调用别人出的错且没有权限看路径时写「调用别人出的错」） */
function watchingText(target: ConditionTargetView, s: { watching: string; watchingCallHidden: string; watchingUnknownError: string }): string {
  const g = target.errorGroup;
  if (!g) return fill(s.watchingUnknownError, { fingerprint: target.name });
  const op = g.operationHidden ? s.watchingCallHidden : g.operation;
  const what = [g.type, op].filter(Boolean).join(" · ") || target.name;
  return fill(s.watching, { what, service: [g.namespace, g.service].filter(Boolean).join("/") });
}
