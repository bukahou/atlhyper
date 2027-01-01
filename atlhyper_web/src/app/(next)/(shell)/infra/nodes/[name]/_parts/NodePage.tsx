"use client";

/**
 * 节点详情：标题（状态、角色、大小）、结论、一排仪表（现在怎样、与平时比）、几张叠加面积图、谁在用、
 * 这个节点上的 Pod（按内存排序）、硬件与系统。都是 0 级数据。仪表与图与不在 K8s 里的机器同一套。
 */
import { useParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { nodeDetailQuery } from "@/queries/infra";
import { nodeProgramsQuery } from "@/queries/machine-programs";
import { insightQuery } from "@/queries/insight";
import { nodeMetricsHistoryQuery } from "@/queries/observe-metrics";
import { useLongPageRange } from "@/ui/hooks/usePageRange";
import { isLongPreset, withinWeek } from "@/ui/hooks/useUiRange";
import { toPoints } from "@/ui/infra/chart-series";
import { chartSpan, historySpan } from "@/ui/infra/chart-span";
import { ChartsWithUsage } from "@/ui/infra/ChartsWithUsage";
import { MachineCharts } from "@/ui/infra/MachineCharts";
import { MachineDisks } from "@/ui/infra/MachineDisks";
import { MachineGauges } from "@/ui/infra/MachineGauges";
import { WhoUses } from "@/ui/infra/usage/WhoUses";
import { InsightLine } from "@/ui/insight/InsightLine";
import { Btn } from "@/ui/primitives/basic";
import { Card, Empty } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { isNotFound } from "@/lib/view-error";
import { useCrumbs } from "@/ui/shell/crumbs";
import { FixedRangeBar } from "@/ui/shell/FixedRangeBar";
import { paths } from "@/lib/paths";
import { NodeHeader } from "./NodeHeader";
import { NodePodsCard } from "./NodePodsCard";
import { NodeSystemCard } from "./NodeSystemCard";

export function NodePage() {
  const { t } = useI18n();
  const s = t.ui.infra;
  const name = decodeURIComponent(useParams<{ name: string }>().name ?? "");
  useCrumbs([{ label: t.ui.shell.nav.infra, href: paths.infra() }, { label: name }]);
  const { clusterId } = useCurrentCluster();
  const { range, fixed } = useLongPageRange();
  const long = isLongPreset(range);
  const now = range.kind === "preset" && !long; // 仪表写的是现在：看过去的一段、按天的历史时，里面不画那一段的小曲线
  const detail = useQuery(nodeDetailQuery(clusterId, name));
  const insight = useQuery(insightQuery("node", clusterId, name));
  const history = useQuery(nodeMetricsHistoryQuery(clusterId, name, historySpan(range)));
  const stored = Boolean(history.data?.stored);
  // 存着的那一段里没有谁在用：自己选的不去取，90 天、1 年取最近 7 天
  const programs = useQuery(nodeProgramsQuery(clusterId, name, chartSpan(withinWeek(range)), useCan()("programs.read") && !(stored && range.kind === "custom")));

  if (detail.isError && !detail.data) {
    // 只有 404 才是「找不到这个节点」；其它错误按错误码说原因并给「重试」（与各块的出错同一个样子）
    const notFound = isNotFound(detail.error);
    return (
      <main className="content">
        <Card className="c12">
          {notFound ? (
            <Empty>{s.node.notFound}</Empty>
          ) : (
            <QueryBlock query={detail} requireCluster>
              {() => null}
            </QueryBlock>
          )}
          <div className="card-bd">
            <Btn small href={paths.infra()}>{s.node.back}</Btn>
          </div>
        </Card>
      </main>
    );
  }
  return (
    <main className="content">
      {fixed && <FixedRangeBar from={fixed.from} to={fixed.to} backHref={paths.node(name)} />}
      <NodeHeader name={name} detail={detail.data} />
      <InsightLine query={insight} />
      {detail.data && <MachineGauges gauges={detail.data.gauges} points={(key) => (now ? toPoints(history.data?.series[key]) : [])} nic={detail.data.node.nic} />}
      <MachineDisks volumes={detail.data?.node.volumes} health={detail.data?.node.health} />
      <ChartsWithUsage
        range={range} stored={stored}
        charts={<MachineCharts history={history} baselines={detail.data?.baselines} absent={detail.data?.gauges.absent} />}
        usage={(note) => <WhoUses query={programs} node note={note} />}
      />
      <NodePodsCard clusterId={clusterId} name={name} counts={detail.data?.node} />
      <NodeSystemCard query={detail} />
    </main>
  );
}
