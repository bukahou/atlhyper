"use client";

/**
 * 总览与事件列表上方：执行结果待核实的方案（不论事件结束没有、挂没挂事件）。每份写明改了什么、为什么待核实、哪天的，
 * 就地能核实；挂在事件上的能过去看。没有待核实的不出这一块；没有读方案的权限时不取。
 */
import { useQuery } from "@tanstack/react-query";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { unverifiedPlansQuery } from "@/queries/plans";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { changeText } from "@/ui/incidents/plan-text";
import { paths } from "@/lib/paths";
import { UiLink } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { planAnchor } from "./plan-anchor";
import { VerifyAction, VerifyWhy } from "./PlanVerify";
import { LoadFailed } from "@/ui/states/LoadFailed";

export function UnverifiedPlans({ clusterId }: { clusterId: string }) {
  const { t } = useI18n();
  const s = t.ui.incidents.plans;
  const can = useCan();
  const now = useNow(60_000);
  const query = useQuery(unverifiedPlansQuery(clusterId, can("commands.read")));
  // 没取到时写出来：不出现等于说「没有要核实的」
  if (query.isError && !query.data) return <Card pad className="c12"><LoadFailed query={query} line what={s.verify.listFailed} /></Card>;
  const plans = query.data ?? [];
  if (plans.length === 0) return null;
  return (
    <Card title={fill(s.verify.listTitle, { n: plans.length })} pad className="c12">
      <p className="mut2 sm">{s.verify.listHint}</p>
      <div className="plans">
        {plans.map((p) => (
          <div key={p.id} className="plan">
            <div className="plan-hd">
              <b>{changeText(p.change, s.change, t.ui.profiles.kindShort)}</b>
              <span className="mut2 sm">{fill(s.verify.endedAt, { time: shortDateTime(p.updatedAt, now) })}</span>
            </div>
            <VerifyWhy plan={p} />
            <div className="row wrap plan-ft">
              <VerifyAction plan={p} />
              {p.incidentId ? (
                <UiLink href={`${paths.incident(p.incidentId)}#${planAnchor(p.id)}`}>{s.verify.toIncident}</UiLink>
              ) : p.source === "capacity" ? (
                <UiLink href={`${paths.capacity()}#${planAnchor(p.id)}`}>{s.verify.toCapacity}</UiLink>
              ) : null}
            </div>
          </div>
        ))}
      </div>
    </Card>
  );
}
