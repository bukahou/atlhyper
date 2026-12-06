"use client";

/**
 * 概览的「Pod 资源」：服务的工作负载（后端按服务名对应规则认）所有 Pod 在顶栏时间范围里的 CPU 与内存。线是最高的 Pod，虚线是每个 Pod 的上限，
 * 平均值写在标题下。数据经 Agent 取 kubelet 统计；认不出工作负载、没有数据时照样占位并写明原因。
 */
import { useQuery } from "@tanstack/react-query";
import type { ServiceDetailView } from "@/api/observe-services";
import type { PodSeriesMetric } from "@/api/pod-series";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { formatBytes } from "@/lib/format";
import { workloadSeriesQuery } from "@/queries/pod-series";
import { ChartCard, TimeChart } from "@/ui/charts/TimeChart";
import { fill } from "@/ui/format/template";
import { Card, Empty } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { useUiRange } from "@/ui/hooks/useUiRange";
import { windowRangeOf } from "@/ui/hooks/windowRange";

type Workload = NonNullable<ServiceDetailView["workload"]>;

const clock = (iso: string) => {
  const d = new Date(iso);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
};

/** 核数：不到 1 核写毫核（K8s 的写法），否则保留两位 */
const coresText = (v: number, unit: string) => (v < 1 ? `${Math.round(v * 1000)}m` : `${Math.round(v * 100) / 100} ${unit}`);

/**
 * 没有链路时那一行说明：三张图为什么是空的；下面的 Pod 资源这段时间有数据时再补一句「不受影响」
 * （按下面 CPU 图同一个查询的结果，同一份缓存；没认出工作负载、还没读到或没有数据时不说）
 */
export function ServiceNoTracesNote({ namespace, workload }: { namespace: string; workload: ServiceDetailView["workload"] }) {
  const { t } = useI18n();
  const d = t.ui.services.detail;
  return (
    <Card className="c12">
      <Empty>
        {d.noTraces}
        {workload && <PodsOkClause namespace={namespace} workload={workload} />}
      </Empty>
    </Card>
  );
}

function PodsOkClause({ namespace, workload }: { namespace: string; workload: Workload }) {
  const { t } = useI18n();
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const query = useQuery(workloadSeriesQuery(clusterId, namespace, workload.kind, workload.name, "cpu", windowRangeOf(range)));
  return (query.data?.points.length ?? 0) > 0 ? <>{t.ui.services.detail.noTracesPodsOk}</> : null;
}

export function ServicePodResources({ namespace, workload }: { namespace: string; workload: ServiceDetailView["workload"] }) {
  const { t } = useI18n();
  if (!workload) {
    return (
      <Card className="c12">
        <Empty>{t.ui.podSeries.noWorkload}</Empty>
      </Card>
    );
  }
  return (
    <>
      <PodResourceChart namespace={namespace} workload={workload} metric="cpu" />
      <PodResourceChart namespace={namespace} workload={workload} metric="memory" />
    </>
  );
}

function PodResourceChart({ namespace, workload, metric }: { namespace: string; workload: Workload; metric: PodSeriesMetric }) {
  const { t } = useI18n();
  const p = t.ui.podSeries;
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const query = useQuery(workloadSeriesQuery(clusterId, namespace, workload.kind, workload.name, metric, windowRangeOf(range)));
  const title = metric === "cpu" ? p.cpu : p.memory;
  const format = metric === "cpu" ? (v: number) => coresText(v, p.cores) : (v: number) => formatBytes(v, 0);
  const d = query.data;
  const last = d && d.points.length > 0 ? d.points[d.points.length - 1] : undefined;
  const parts: string[] = [];
  if (d?.freshness.stale && d.freshness.lastAt) parts.push(fill(p.subStale, { time: clock(d.freshness.lastAt) }));
  else if (last) parts.push(fill(p.sub, { avg: format(last.value) }));
  if (d && d.limit === null) parts.push(p.noLimit);
  return (
    <ChartCard className="c6" title={title} sub={parts.join(" · ")} value={last ? format(last.max) : undefined}>
      <QueryBlock query={query} requireCluster>
        {(v) => (
          <TimeChart
            points={v.points.map((pt) => ({ t: Date.parse(pt.at), v: pt.max }))}
            format={format}
            label={title}
            empty={p.empty}
            refLine={v.limit !== null ? { value: v.limit, label: fill(p.limit, { value: format(v.limit) }) } : undefined}
          />
        )}
      </QueryBlock>
    </ChartCard>
  );
}
