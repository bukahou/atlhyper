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
import { workloadSeriesQuery } from "@/queries/pod-series";
import { PodSeriesCard } from "@/ui/charts/PodSeriesCard";
import { Card, Empty } from "@/ui/primitives/layout";
import { useUiRange } from "@/ui/hooks/useUiRange";
import { windowRangeOf } from "@/ui/hooks/windowRange";

type Workload = NonNullable<ServiceDetailView["workload"]>;

/**
 * 没有统计时那一行说明：三张图为什么是空的（没有链路数据，还是这段时间没有请求）；下面的 Pod 资源这段时间有数据时再补一句「不受影响」
 * （按下面 CPU 图同一个查询的结果，同一份缓存；没认出工作负载、还没读到或没有数据时不说）
 */
export function ServiceNoTracesNote({ namespace, workload, seenInTraces }: { namespace: string; workload: ServiceDetailView["workload"]; seenInTraces: boolean }) {
  const { t } = useI18n();
  const d = t.ui.services.detail;
  return (
    <Card className="c12">
      <Empty>
        {seenInTraces ? d.noRequests : d.noTraces}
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
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const query = useQuery(workloadSeriesQuery(clusterId, namespace, workload.kind, workload.name, metric, windowRangeOf(range)));
  return <PodSeriesCard query={query} metric={metric} scope="workload" className="c6" />;
}
