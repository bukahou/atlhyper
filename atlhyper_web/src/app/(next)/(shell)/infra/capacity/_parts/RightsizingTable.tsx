"use client";

/**
 * 申请的和实际用的：只列要处理的工作负载（判断、建议值、能省多少都由后端给）。量条的底是上限、蓝条是实际 P95、竖线是申请。
 * 「生成方案」要 cluster.operate；方案目前只能改 Deployment，其余对象不给按钮、写明原因。已有没结束的方案时不再给按钮。
 */
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { CapacityRightsizing, ResourceUse, RightsizingItem } from "@/api/capacity";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { proposeCapacityPlanMutation } from "@/queries/capacity";
import { fill } from "@/ui/format/template";
import { amountText, resourceBar } from "@/ui/capacity/capacity-text";
import { Btn, Tag, type Tone } from "@/ui/primitives/basic";
import { Table } from "@/ui/primitives/table";
import { LockedAction } from "@/ui/states/Locked";

const OPEN_PLAN = new Set(["proposed", "executing", "watching", "rolling_back"]);
const VERDICT_TONE: Record<string, Tone> = { tight: "crit", under: "warn" };

/** 表本身与「其余几个」（卡片外壳与标题由页面给） */
export function RightsizingTable({ data, real }: { data: CapacityRightsizing; real: boolean }) {
  const { t } = useI18n();
  const s = t.ui.capacity;
  const r = s.rightsizing;
  const can = useCan();
  const { clusterId } = useCurrentCluster();
  const propose = useMutation(proposeCapacityPlanMutation(clusterId));

  const bar = (resource: "cpu" | "memory", u: ResourceUse) => {
    const b = resourceBar(u);
    const amount = (v: number | null) => (v === null ? "—" : amountText(resource, v, s));
    return (
      <span className="rs">
        <i className={b.tone}>
          <u style={{ width: `${b.usePct}%` }} />
          {b.reqPct !== null && <b style={{ left: `${Math.min(99, b.reqPct)}%` }} />}
        </i>
        <small>{u.request === null ? fill(r.barNoRequest, { p95: amount(u.p95) }) : fill(r.bar, { req: amount(u.request), p95: amount(u.p95) })}</small>
      </span>
    );
  };

  const advice = (it: RightsizingItem) => {
    const sg = it.suggestion;
    if (!sg) return <span className="mut2">{r.verdicts[it.verdict]}</span>;
    return fill(r.advice[sg.code], {
      resource: r.resources[sg.resource],
      container: sg.container,
      to: amountText(sg.resource, sg.to, s),
      pods: it.pods,
      saves: amountText(sg.resource, sg.savings, s),
    });
  };

  const hasOpenPlan = (it: RightsizingItem) =>
    data.plans.some((p) => OPEN_PLAN.has(p.status) && p.change.target.kind === it.workload.kind && p.change.target.namespace === it.workload.namespace && p.change.target.name === it.workload.name);

  const action = (it: RightsizingItem) => {
    if (!it.suggestion) return null;
    if (!it.planable) return <span className="xs mut2" title={r.notPlanable}>{r.notPlanable}</span>;
    if (hasOpenPlan(it)) return <span className="xs mut2">{r.proposed}</span>;
    if (!real || !can("cluster.operate")) return <LockedAction need="cluster.operate">{r.plan}</LockedAction>;
    return (
      <Btn
        small
        disabled={propose.isPending}
        onClick={() => propose.mutate(it.workload, { onSuccess: () => toast(r.proposed), onError: () => toast.error(r.failed) })}
      >
        {r.plan}
      </Btn>
    );
  };

  const empty = !data.computedAt ? r.empty : data.rest.fine === 0 && data.items.length === 0 ? r.noUsage : r.nothing;
  return (
    <>
      {data.items.length === 0 ? (
        <div className="empty">{empty}</div>
      ) : (
        <Table
          label={r.title}
          columns={[
            { key: "workload", header: r.colWorkload, width: "minmax(130px,1.1fr)", wrap: true },
            { key: "cpu", header: r.colCpu, width: "minmax(150px,1.3fr)" },
            { key: "memory", header: r.colMemory, width: "minmax(150px,1.3fr)" },
            { key: "advice", header: r.colAdvice, width: "minmax(190px,1.7fr)", wrap: true },
            { key: "tag", header: "", width: "64px", align: "right" },
            { key: "plan", header: "", width: "minmax(96px,auto)", align: "right" },
          ]}
          rows={data.items.map((it) => {
            const c = it.containers.find((x) => x.name === it.suggestion?.container) ?? it.containers[0];
            return {
              key: `${it.workload.namespace}/${it.workload.kind}/${it.workload.name}`,
              cells: {
                workload: (
                  <span className="two">
                    <b className="mono">{it.workload.name}</b>
                    <small>{fill(r.sub, { namespace: it.workload.namespace, n: it.pods })}</small>
                  </span>
                ),
                cpu: c ? bar("cpu", c.cpu) : "—",
                memory: c ? bar("memory", c.memory) : "—",
                advice: advice(it),
                tag: <Tag tone={VERDICT_TONE[it.verdict] ?? ""}>{r.verdicts[it.verdict]}</Tag>,
                plan: action(it),
              },
            };
          })}
        />
      )}
      {(data.rest.fine > 0 || data.rest.noData > 0) && <div className="card-ft">{fill(r.rest, { fine: data.rest.fine, noData: data.rest.noData })}</div>}
    </>
  );
}
