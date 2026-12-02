"use client";

/**
 * 下一步：这起事件的方案（AtlHyper 给出的具体改动）。行的画法与批准流程在共用的 PlanList（容量页也用）。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useCan } from "@/hooks/useCan";
import { plansQuery } from "@/queries/plans";
import { Card } from "@/ui/primitives/layout";
import { PlanList } from "@/ui/plans/PlanList";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { Locked } from "@/ui/states/Locked";

export function NextStepsCard({ incidentId }: { incidentId: string }) {
  const { t } = useI18n();
  const s = t.ui.incidents.plans;
  const { clusterId } = useCurrentCluster();
  const can = useCan();
  // 方案与指令历史同一条权限（1 级）
  const allowed = can("commands.read");
  const query = useQuery({ ...plansQuery(clusterId, incidentId), enabled: allowed && clusterId !== "" && incidentId !== "" });

  return (
    <Card title={s.title} aside={<span>{s.hint}</span>} className="c12">
      {allowed ? (
        <QueryBlock query={query} requireCluster isEmpty={(d) => d.length === 0} empty={s.none}>
          {(plans) => <PlanList plans={plans} />}
        </QueryBlock>
      ) : (
        <Locked need="commands.read" />
      )}
    </Card>
  );
}
