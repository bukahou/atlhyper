"use client";

/**
 * 下一步 / 做了什么：这起事件的方案（AtlHyper 给出的具体改动）。行的画法与批准流程在共用的 PlanList（容量页也用）。
 * 事件恢复后标题改成「做了什么」；调查给出、没法直接执行的建议列为「其它办法」（AI 写的内容，与调查同一条权限）；
 * 调查结论已出时这些建议已在调查卡里列出，这里只留一句指过去的话。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useCan } from "@/hooks/useCan";
import { investigationQuery } from "@/queries/aiops";
import { plansQuery } from "@/queries/plans";
import { Card } from "@/ui/primitives/layout";
import { PlanList } from "@/ui/plans/PlanList";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { Locked } from "@/ui/states/Locked";
import { INVESTIGATION_ANCHOR } from "@/ui/incidents/EvidencePanel";
import { otherAdviceMode } from "@/lib/incident/advice";
import { AdviceAsOf } from "./InvestigationCard";

export function NextStepsCard({ incidentId, recovered }: { incidentId: string; recovered: boolean }) {
  const { t } = useI18n();
  const s = t.ui.incidents.plans;
  const { clusterId } = useCurrentCluster();
  const can = useCan();
  // 方案与指令历史同一条权限（1 级）
  const allowed = can("commands.read");
  const query = useQuery({ ...plansQuery(clusterId, incidentId), enabled: allowed && clusterId !== "" && incidentId !== "" });
  const canReason = can("ai.analyze");
  const investigation = useQuery(investigationQuery(incidentId, canReason));
  const others = (investigation.data?.proposals ?? []).filter((p) => !p.change);
  const othersMode = otherAdviceMode(investigation.data);

  return (
    <Card title={recovered ? s.titleDone : s.title} aside={<span>{recovered ? s.hintDone : s.hint}</span>} className="c12">
      {allowed ? (
        <QueryBlock query={query} requireCluster isEmpty={(d) => d.length === 0} empty={recovered ? s.noneDone : s.none}>
          {(plans) => <PlanList plans={plans} />}
        </QueryBlock>
      ) : (
        <Locked need="commands.read" />
      )}
      {canReason && othersMode === "pointer" && (
        <p className="card-bd sm mut2">
          {s.othersListed} <a href={`#${INVESTIGATION_ANCHOR}`}>{s.othersListedLink}</a>
        </p>
      )}
      {canReason && othersMode === "list" && (
        <div className="card-bd">
          <h3 className="sm">{s.others}</h3>
          {investigation.data && <AdviceAsOf x={investigation.data} />}
          {others.map((p, i) => (
            <div key={i} className="plan">
              <b>{p.title}</b>
              {p.rationale && <p className="mut2">{p.rationale}</p>}
              {p.command && <p className="plan-change mono">{p.command}</p>}
            </div>
          ))}
        </div>
      )}
    </Card>
  );
}
