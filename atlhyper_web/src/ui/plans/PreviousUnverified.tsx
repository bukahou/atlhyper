"use client";

/** 待批准的方案：同一对象上一次（几次）的执行结果还没核实——批准前写明是哪一次、为什么，挂在事件上的能过去核实 */
import type { ActionPlan } from "@/api/plans";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { paths } from "@/lib/paths";
import { UiLink } from "@/ui/primitives/basic";
import { planAnchor } from "./plan-anchor";

export function PreviousUnverified({ plan, now }: { plan: ActionPlan; now: Date }) {
  const s = useI18n().t.ui.incidents.plans;
  return plan.previousUnverified.map((u) => (
    <p key={u.planId} className="sm crit">
      {fill(s.verify.previous, { time: shortDateTime(u.endedAt, now), why: s.verify.why[u.reason] })}
      {u.incidentId && (
        <>
          {" "}
          <UiLink href={`${paths.incident(u.incidentId)}#${planAnchor(u.planId)}`}>{s.verify.toPrevious}</UiLink>
        </>
      )}
    </p>
  ));
}
