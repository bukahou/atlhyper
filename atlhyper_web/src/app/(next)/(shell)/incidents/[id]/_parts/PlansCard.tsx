"use client";

/**
 * AtlHyper 能执行的改动（方案；批准、执行、改回去的确认在共用的 PlanList）。有在等人的时，标题就写要人做什么、那几份排在最前。
 * 同一对象上一起事件留下、没有自动改回的改动另列一块，点得到上一起。方案没读到时写没取到，不当成没有。
 * 方案与指令历史同一条权限（commands.read），没有调查权限的人也看得到方案；一份都没有时不出这一块
 */
import { useState } from "react";
import Link from "next/link";
import type { UseQueryResult } from "@tanstack/react-query";
import type { ActionPlan, PlanListing as Listing } from "@/api/plans";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { PlanList } from "@/ui/plans/PlanList";
import { Card } from "@/ui/primitives/layout";
import { waitingPlans } from "@/lib/incident/todo";
import { plansWaitingText } from "@/ui/plans/waiting-text";
import { Hint } from "@/ui/primitives/Hint";
import { QueryBlock } from "@/ui/states/QueryBlock";

export const PLANS_ANCHOR = "incident-plans";

/** 执行过、有了结果的 */
const FINISHED = new Set(["succeeded", "failed", "rolled_back", "rollback_failed"]);
/** 等批准、在执行、待核实的整张展开；打开页面时就已经有结果的收成一行 */
export const needsEyes = (p: ActionPlan) => p.needsVerification !== "" || ["proposed", "executing", "watching", "rolling_back"].includes(p.status);

/** 这次打开页面期间见过还没完的方案：看着它出结果、刚写完核实，都不在眼前收起来 */
function useKeptOpen(plans: ActionPlan[]) {
  const [seen, setSeen] = useState<ReadonlySet<string>>(new Set());
  const fresh = plans.filter((p) => needsEyes(p) && !seen.has(p.id));
  if (fresh.length > 0) setSeen(new Set([...seen, ...fresh.map((p) => p.id)]));
  return (p: ActionPlan) => needsEyes(p) || seen.has(p.id);
}

/** 有没有要列的：一份方案都没有、上一起也没留下改动时，整块不出现 */
export const hasPlans = (query: UseQueryResult<Listing>) => query.isError || (query.data?.plans.length ?? 0) > 0 || (query.data?.leftover.length ?? 0) > 0;

export function PlansCard({ query, recovered }: { query: UseQueryResult<Listing>; recovered: boolean }) {
  const { t } = useI18n();
  const n = t.ui.incidentPage.next;
  const s = t.ui.incidents.plans;
  const listing = query.data;
  const open = useKeptOpen(listing?.plans ?? []);
  const omitted = listing?.finishedOmitted ?? 0;
  const leftover = listing?.leftover ?? [];
  const shown = query.isError || (listing?.plans.length ?? 0) > 0;
  const waiting = waitingPlans(listing?.plans ?? []);
  // 还有等批准的方案时按「能执行的改动」列；都处理过了、事件也恢复了，或者全都执行完了，才说做了什么
  const done = waiting.length === 0 && (recovered || (!!listing && listing.plans.length > 0 && listing.plans.every((p) => FINISHED.has(p.status))));
  // 都要去别处改的，不说「批准后由它执行」
  const hint = waiting.length > 0 && waiting.every((p) => p.manualEdit) ? s.manual.hint : s.hint;
  return (
    <Card id={PLANS_ANCHOR} title={waiting.length > 0 ? plansWaitingText(waiting, t.ui.glance.todo) : done ? n.plansDone : n.plans} aside={<Hint>{done ? s.hintDone : hint}</Hint>} className="g-plans">
      <div className="card-bd if-plans">
        {shown && (
          <QueryBlock query={query} requireCluster>
            {(d) => (
              <>
                <PlanList plans={[...waiting, ...d.plans.filter((p) => open(p) && !waiting.includes(p))]} />
                {d.plans.filter((p) => !open(p)).map((p) => (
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
