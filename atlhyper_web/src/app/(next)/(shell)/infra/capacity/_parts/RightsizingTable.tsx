"use client";

/**
 * 申请的和实际用的：只列要处理的工作负载（判断、建议值、能省多少都由后端给）。量条的底是上限、蓝条是实际 P95、竖线是申请。
 * 申请看着多了、但后端证明不了实际用量首末之间一直有读数（lowerHeld）的不给调低的建议、没有「生成方案」，建议一栏按原因码写为什么、下面一行写估算（数都由后端给）。
 * 带 sidecar 的工作负载在建议下面各写一行 sidecar 的申请与实际用量：它们还不能在这里改，没有建议。
 * 「生成方案」要 cluster.operate，点了先确认；后端判为不能生成方案（planable 为假）的对象不给按钮、写明原因。已有没结束的方案（后端给 planOpen 与它的编号）时不再给按钮，点过去看那一份。
 * 这一次计算的建议失效时后端不给建议、给原因码（suggestionsUnavailable），表上方按码写一句；生成方案被拒时按原因码说明。
 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { CapacityRightsizing, ResourceUse, RightsizingItem } from "@/api/capacity";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { proposeCapacityPlanMutation } from "@/queries/capacity";
import { viewErrorCode } from "@/lib/view-error";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Icon } from "@/ui/primitives/icons";
import { amountText, resourceBar } from "@/ui/capacity/capacity-text";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import type { Tone } from "@/types/tone";
import { Btn, Tag } from "@/ui/primitives/basic";
import { useFirstRows } from "@/ui/primitives/MoreRows";
import { Table } from "@/ui/primitives/table";
import { planAnchor } from "@/ui/plans/plan-anchor";
import { LockedAction } from "@/ui/states/Locked";

/** 先列最要紧的几个（先后由后端排：有危险的在前，再是省得多的），其余点开 */
const SHOWN = 12;

const VERDICT_TONE: Record<string, Tone> = { tight: "crit", under: "warn" };

/** 表本身与「其余几个」（卡片外壳与标题由页面给） */
export function RightsizingTable({ data }: { data: CapacityRightsizing }) {
  const { t } = useI18n();
  const s = t.ui.capacity;
  const r = s.rightsizing;
  const can = useCan();
  const { clusterId } = useCurrentCluster();
  const propose = useMutation(proposeCapacityPlanMutation(clusterId));
  const [confirming, setConfirming] = useState<RightsizingItem | null>(null);
  const now = useNow();
  const unavailable = data.suggestionsUnavailable;

  const amountsOf = (resource: "cpu" | "memory", u: ResourceUse) => {
    const amount = (v: number | null) => (v === null ? "—" : amountText(resource, v, s));
    return u.request === null ? fill(r.barNoRequest, { p95: amount(u.p95) }) : fill(r.bar, { req: amount(u.request), p95: amount(u.p95) });
  };
  /** 工作负载里的 sidecar：各一行，只说申请与实际用量（后端不给它们判断与建议） */
  const sidecars = (it: RightsizingItem) =>
    it.containers.filter((x) => x.sidecar).map((x) => (
      <small key={x.name} className="mut2" style={{ display: "block" }}>
        {fill(r.sidecar, { container: x.name, cpu: amountsOf("cpu", x.cpu), memory: amountsOf("memory", x.memory) })}
      </small>
    ));

  const bar = (resource: "cpu" | "memory", u: ResourceUse) => {
    const b = resourceBar(u);
    return (
      <span className="rs">
        <i className={b.tone}>
          <u style={{ width: `${b.usePct}%` }} />
          {b.reqPct !== null && <b style={{ left: `${Math.min(99, b.reqPct)}%` }} />}
        </i>
        <small>{amountsOf(resource, u)}</small>
      </span>
    );
  };

  const advice = (it: RightsizingItem) => {
    const sg = it.suggestion;
    const held = it.lowerHeld;
    if (!sg && held) {
      const est = held.estimate;
      return (
        <span className="mut2">
          {fill(r.lowerHeld[held.reason], {
            resource: r.resources[held.resource],
            container: held.container,
            coverage: held.coverageHours,
            need: held.needHours,
            short: held.shortHours,
            span: held.spanHours,
            pct: held.needPct,
            pods: held.pods,
            uncovered: held.uncoveredPods,
          })}
          {est && <small style={{ display: "block" }}>{fill(r.lowerEstimate, { to: amountText(est.resource, est.to, s), saves: amountText(est.resource, est.savings, s) })}</small>}
        </span>
      );
    }
    if (!sg) return <span className="mut2">{r.verdicts[it.verdict]}</span>;
    return fill(sg.throttledPct === null ? r.advice[sg.code] : r.advice.raise_limit_throttled, {
      resource: r.resources[sg.resource],
      pct: sg.throttledPct ?? 0,
      container: sg.container,
      to: amountText(sg.resource, sg.to, s),
      pods: it.pods,
      saves: amountText(sg.resource, sg.savings, s),
    });
  };

  const action = (it: RightsizingItem) => {
    if (!it.suggestion) return null;
    if (!it.planable) return <span className="xs mut2" title={r.notPlanable}>{r.notPlanable}</span>;
    if (it.planOpen) return <a className="ed-link xs" href={`#${planAnchor(it.openPlanId)}`}>{r.openPlan}</a>;
    if (!can("cluster.operate")) return <LockedAction need="cluster.operate">{r.plan}</LockedAction>;
    return (
      <Btn small disabled={propose.isPending} onClick={() => setConfirming(it)}>
        {r.plan}
      </Btn>
    );
  };

  const { shown, more } = useFirstRows(data.items, SHOWN);
  const noneYet = data.rest.tooShort > 0 ? fill(r.tooShort, { hours: data.params.minUsageHours }) : r.noUsage;
  const empty = !data.computedAt ? r.empty : data.rest.fine === 0 && data.items.length === 0 ? noneYet : r.nothing;
  return (
    <>
      {unavailable && (
        <p className="mnote warn" style={{ margin: "0 16px 8px" }}>
          <Icon name="alert" />
          <span>{fill(r.unavailable[unavailable.code], { validUntil: shortDateTime(unavailable.validUntil, now) })}</span>
        </p>
      )}
      {data.items.length === 0 ? (
        <div className="empty">{empty}</div>
      ) : (
        <Table
          ownPhone
          label={r.title}
          columns={[
            { key: "workload", header: r.colWorkload, width: "minmax(130px,1.1fr)", wrap: true },
            { key: "cpu", header: r.colCpu, width: "minmax(150px,1.3fr)" },
            { key: "memory", header: r.colMemory, width: "minmax(150px,1.3fr)" },
            { key: "advice", header: r.colAdvice, width: "minmax(190px,1.7fr)", wrap: true },
            { key: "tag", header: "", width: "64px", align: "right" },
            { key: "plan", header: "", width: "minmax(96px,auto)", align: "right" },
          ]}
          rows={shown.map((it) => {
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
                advice: <span>{advice(it)}{sidecars(it)}</span>,
                tag: <Tag tone={VERDICT_TONE[it.verdict] ?? ""}>{r.verdicts[it.verdict]}</Tag>,
                plan: action(it),
              },
            };
          })}
        />
      )}
      {more}
      {(data.rest.fine > 0 || data.rest.noData > 0) && <div className="card-ft">{fill(r.rest, { fine: data.rest.fine, noData: data.rest.noData })}</div>}
      {confirming && (
        <ConfirmModal
          title={fill(r.confirmTitle, { workload: confirming.workload.name })}
          confirm={r.confirm}
          pending={propose.isPending}
          onClose={() => setConfirming(null)}
          onConfirm={() =>
            propose.mutate(confirming.workload, {
              onSuccess: () => {
                toast(r.proposed);
                setConfirming(null);
              },
              onError: (e) => toast.error(r.proposeFailed[viewErrorCode(e) ?? ""] ?? r.failed),
            })
          }
        >
          <p>{advice(confirming)}</p>
          <p className="mut2">{r.confirmBody}</p>
          <p className="mut2">{t.ui.common.auditNote}</p>
        </ConfirmModal>
      )}
    </>
  );
}
