"use client";

/**
 * 主卡：查清了 / 没查清先说原因与怎么改；正在查、没查完、没查过说现在知道的与能做的；计划内的说为什么断；
 * 没有读结论的权限时只说原因查清没有、要什么权限。每一种底下都接「接下来做什么」（有内容时才出）
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { IncidentChain, IncidentDetail, IncidentInvestigation } from "@/api/aiops";
import { useCan } from "@/hooks/useCan";
import { useSessionReady } from "@/hooks/useSessionReady";
import { useI18n } from "@/i18n/context";
import { expectedNotice } from "@/lib/incident/expected";
import type { MainKind } from "@/lib/incident/page";
import { shortDateTime } from "@/ui/format/time";
import { INVESTIGATION_ANCHOR } from "@/ui/incidents/EvidencePanel";
import { isActive } from "@/ui/incidents/format";
import { paths } from "@/ui/paths";
import { Btn } from "@/ui/primitives/basic";
import { useLockText } from "@/ui/hooks/useLockText";
import { useLoginHref } from "@/ui/hooks/useLoginHref";
import { AccessPending } from "@/ui/states/Connection";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { Conclusion } from "./Conclusion";
import { MomentLine } from "./MomentLine";
import { NextSection } from "./NextSection";
import { PendingBody, StartInvestigation } from "./PendingBody";

export interface MainCardProps {
  x: IncidentDetail;
  kind: MainKind;
  investigation: UseQueryResult<IncidentInvestigation>;
  chain: IncidentChain | undefined;
  now: Date;
}

export function MainCard(props: MainCardProps) {
  const { x, kind, investigation } = props;
  const recovered = !isActive(x.state);
  return (
    <section id={INVESTIGATION_ANCHOR} className="card if-main">
      {kind === "planned" ? (
        <Planned x={x} now={props.now} />
      ) : kind === "locked" ? (
        <LockedCause x={x} now={props.now} />
      ) : (
        // 详情说查到哪一步比调查结果旧（调查结果查的时候 3 秒一刷）：以调查结果为准
        <QueryBlock query={investigation}>
          {(inv) => (inv.status === "done" ? <Conclusion x={x} inv={inv} now={props.now} /> : <PendingBody x={x} inv={inv} chain={props.chain} now={props.now} />)}
        </QueryBlock>
      )}
      <NextSection incidentId={x.id} recovered={recovered} investigation={investigation.data?.status === "done" ? investigation.data : undefined} />
    </section>
  );
}

/** 计划内：为什么断、怎么处理、来龙去脉；是维护时段、看的人能管通知设置时可以去看那一条 */
function Planned({ x, now }: { x: IncidentDetail; now: Date }) {
  const { t } = useI18n();
  const m = t.ui.incidentPage.main;
  const can = useCan();
  const notice = expectedNotice(x, t.ui.expected, (iso) => shortDateTime(iso, now), now);
  const windowId = x.expected?.windowId;
  return (
    <div className="if-cause planned">
      <h2>{m.planned}</h2>
      {notice && (
        <dl className="if-why">
          <dt>{m.why}</dt>
          <dd>{notice.text}</dd>
          <dt>{m.how}</dt>
          <dd className="sub">{notice.rule}</dd>
        </dl>
      )}
      {(windowId != null || can("ai.analyze")) && (
        <span className="row wrap">
          {windowId != null && <Btn small href={paths.maintenanceWindow(windowId)}>{t.ui.expected.viewWindow}</Btn>}
          {can("ai.analyze") && <StartInvestigation id={x.id} label={t.ui.incidents.investigation.start} />}
        </span>
      )}
      <MomentLine moments={x.moments} planned now={now} />
    </div>
  );
}

/** 没有权限：一处说清，不在每张卡上各锁一次 */
function LockedCause({ x, now }: { x: IncidentDetail; now: Date }) {
  const { t } = useI18n();
  const c = t.ui.incidentPage.locked;
  const lock = useLockText("ai.analyze", "see");
  const ready = useSessionReady();
  const login = useLoginHref();
  if (!ready) return <AccessPending />;
  return (
    <div className="if-cause">
      <h2>{c.title[x.investigationState ?? "none"]}</h2>
      <p className="mut">{c.body}</p>
      <p className="mut2 sm">{`${lock.title}${c.sep}${lock.hint}`}</p>
      {!lock.loggedIn && <span><Btn small href={login}>{t.ui.common.login}</Btn></span>}
      <MomentLine moments={x.moments} planned={false} now={now} />
    </div>
  );
}
