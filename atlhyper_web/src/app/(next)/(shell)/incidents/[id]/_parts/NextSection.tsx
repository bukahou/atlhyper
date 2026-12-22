"use client";

/**
 * 接下来做什么：调查给的几条建议，下面是 AtlHyper 能执行的改动（方案；批准、执行、改回去的确认在共用的 PlanList）。
 * 方案与指令历史同一条权限（commands.read），没有调查权限的人也看得到方案；没有结论时只在有方案时出这一块
 */
import { useQuery } from "@tanstack/react-query";
import type { IncidentInvestigation } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { adviceNote, adviceWrittenAt } from "@/lib/incident/advice";
import { plansQuery } from "@/queries/plans";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { PlanList } from "@/ui/plans/PlanList";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { ReinvestigateButton } from "./ReinvestigateButton";

export function NextSection({ incidentId, recovered, investigation }: { incidentId: string; recovered: boolean; investigation?: IncidentInvestigation }) {
  const { t } = useI18n();
  const n = t.ui.incidentPage.next;
  const s = t.ui.incidents.plans;
  const { clusterId } = useCurrentCluster();
  const allowed = useCan()("commands.read");
  const query = useQuery({ ...plansQuery(clusterId, incidentId), enabled: allowed && clusterId !== "" && incidentId !== "" });
  const proposals = investigation?.proposals ?? [];
  const unclear = investigation?.conclusion === "unclear";
  const showPlans = allowed && (query.isError || (query.data?.length ?? 0) > 0);
  // 还有等批准的方案时按「能执行的改动」列；都处理过了、事件也恢复了才说做了什么
  const done = recovered && !query.data?.some((p) => p.status === "proposed");
  if (proposals.length === 0 && !unclear && !showPlans) return null;
  return (
    <section className="if-sec">
      <h3>{n.title}</h3>
      {investigation && proposals.length > 0 && <AdviceAsOf x={investigation} />}
      {(proposals.length > 0 || unclear) && (
        <ol className="if-todo">
          {proposals.map((p, i) => (
            <li key={i}>
              <div>
                <b>{p.title}</b>
                <p>{p.rationale}</p>
                {p.command && <code>{p.command}</code>}
              </div>
            </li>
          ))}
          {unclear && investigation && (
            <li>
              <div>
                <b>{t.ui.incidentPage.main.rerunLead}</b>
                <p><ReinvestigateButton id={incidentId} maxLength={investigation.noteMaxLength} initialNote={investigation.lastFailure?.note} /></p>
              </div>
            </li>
          )}
        </ol>
      )}
      {showPlans && (
        <div className="if-plans">
          <h3>
            {done ? n.plansDone : n.plans}
            <span>{done ? s.hintDone : s.hint}</span>
          </h3>
          <QueryBlock query={query} requireCluster>
            {(plans) => <PlanList plans={plans} />}
          </QueryBlock>
        </div>
      )}
    </section>
  );
}

/** 建议是什么时候写的；事件之后已恢复、关闭或又开始新的一轮时，写明现在可能不再适用（码与时刻由后端给） */
function AdviceAsOf({ x }: { x: IncidentInvestigation }) {
  const { t } = useI18n();
  const now = useNow(60_000);
  const texts = t.ui.incidents.investigation.advice;
  const format = (iso: string) => shortDateTime(iso, now);
  const note = adviceNote(x, texts, format);
  return note ? (
    <p className="sm warn" role="status">
      {note}
    </p>
  ) : (
    <p className="xs mut2">{adviceWrittenAt(x, texts, format)}</p>
  );
}
