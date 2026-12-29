"use client";

/**
 * 节点详情：标题（状态、角色、大小）、结论、七张图（CPU、内存、内存压力、磁盘读写、网络、温度、磁盘空间）、
 * 这个节点上的 Pod（按内存排序）、硬件与系统。都是 0 级数据。
 */
import { useParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { nodeDetailQuery } from "@/queries/infra";
import { insightQuery } from "@/queries/insight";
import { nodeMetricsHistoryQuery } from "@/queries/observe-metrics";
import { NodeCharts, useRangeHours } from "@/ui/infra/NodeCharts";
import { InsightLine } from "@/ui/insight/InsightLine";
import { Btn } from "@/ui/primitives/basic";
import { Card, Empty } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { isNotFound } from "@/lib/view-error";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/ui/paths";
import { NodeHeader } from "./NodeHeader";
import { NodePodsCard } from "./NodePodsCard";
import { NodeSystemCard } from "./NodeSystemCard";

export function NodePage() {
  const { t } = useI18n();
  const s = t.ui.infra;
  const name = decodeURIComponent(useParams<{ name: string }>().name ?? "");
  useCrumbs([{ label: s.crumb, href: paths.infra() }, { label: name }]);
  const { clusterId } = useCurrentCluster();
  const detail = useQuery(nodeDetailQuery(clusterId, name));
  const insight = useQuery(insightQuery("node", clusterId, name));
  const history = useQuery(nodeMetricsHistoryQuery(clusterId, name, useRangeHours()));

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
      <NodeHeader name={name} detail={detail.data} />
      <InsightLine query={insight} />
      <NodeCharts history={history} size={detail.data?.system} baselines={detail.data?.baselines} nic={detail.data?.node.nic} />
      <NodePodsCard clusterId={clusterId} name={name} counts={detail.data?.node} />
      <NodeSystemCard query={detail} />
    </main>
  );
}
