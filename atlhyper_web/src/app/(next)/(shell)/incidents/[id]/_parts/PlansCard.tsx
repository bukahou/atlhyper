"use client";

/**
 * AtlHyper 能执行的改动（方案；批准、执行、改回去的确认在共用的 PlanList）。
 * 同一对象上一起事件留下、没有自动改回的改动另列一块，点得到上一起。方案没读到时写没取到，不当成没有。
 * 方案与指令历史同一条权限（commands.read），没有调查权限的人也看得到方案；一份都没有时不出这一块
 */
import Link from "next/link";
import type { UseQueryResult } from "@tanstack/react-query";
import type { ActionPlan, PlanListing as Listing } from "@/api/plans";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { paths } from "@/ui/paths";
import { PlanList } from "@/ui/plans/PlanList";
import { Card } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { PLANS_ANCHOR } from "./TodoCard";

/** 等批准、在执行、待核实的整张展开；已经有结果的收成一行 */
const needsEyes = (p: ActionPlan) => p.needsVerification !== "" || ["proposed", "executing", "watching", "rolling_back"].includes(p.status);

export function PlansCard({ query, recovered }: { query: UseQueryResult<Listing>; recovered: boolean }) {
  const { t } = useI18n();
  const n = t.ui.incidentPage.next;
  const s = t.ui.incidents.plans;
  const listing = query.data;
  const omitted = listing?.finishedOmitted ?? 0;
  const leftover = listing?.leftover ?? [];
  const shown = query.isError || (listing?.plans.length ?? 0) > 0;
  // 还有等批准的方案时按「能执行的改动」列；都处理过了、事件也恢复了才说做了什么
  const done = recovered && !listing?.plans.some((p) => p.status === "proposed");
  if (!shown && leftover.length === 0) return null;
  return (
    <Card id={PLANS_ANCHOR} title={done ? n.plansDone : n.plans} aside={<span>{done ? s.hintDone : s.hint}</span>} className="c12 g-plans">
      <div className="card-bd if-plans">
        {shown && (
          <QueryBlock query={query} requireCluster>
            {(d) => (
              <>
                <PlanList plans={d.plans.filter(needsEyes)} />
                {d.plans.filter((p) => !needsEyes(p)).map((p) => (
                  <details key={p.id} className="g-plan-done">
                    <summary>
                      {p.title || t.ui.incidentPage.next.plans} <small>{s.status[p.status] ?? p.status}</small>
                    </summary>
                    <PlanList plans={[p]} />
                  </details>
                ))}
              </>
            )}
          </QueryBlock>
        )}
        {omitted > 0 && <p className="xs mut2">{fill(n.omitted, { n: omitted })}</p>}
        {leftover.length > 0 && (
          <>
            <h3>
              {n.leftover} <span>{n.leftoverHint}</span>
            </h3>
            <PlanList plans={leftover} />
            {[...new Set(leftover.map((p) => p.incidentId))].map((id) => (
              <p key={id} className="sm">
                <Link className="ed-link" href={paths.incident(id)}>{n.leftoverFrom}</Link>
              </p>
            ))}
          </>
        )}
      </div>
    </Card>
  );
}
