"use client";

/**
 * 节点详情：标题（状态、角色、大小）、结论、六张图（CPU、内存、内存压力、磁盘读写、网络、温度）、
 * 这个节点上的 Pod（按内存排序）、硬件与系统。都是 0 级数据。
 */
import { useParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { nodeDetailQuery } from "@/queries/infra";
import { insightQuery } from "@/queries/insight";
import { InsightLine } from "@/ui/insight/InsightLine";
import { Btn } from "@/ui/primitives/basic";
import { Card, Empty } from "@/ui/primitives/layout";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/ui/paths";
import { NodeCharts } from "./_parts/NodeCharts";
import { NodeHeader } from "./_parts/NodeHeader";
import { NodePodsCard } from "./_parts/NodePodsCard";
import { NodeSystemCard } from "./_parts/NodeSystemCard";

export default function NodePage() {
  const { t } = useI18n();
  const s = t.ui.infra;
  const name = decodeURIComponent(useParams<{ name: string }>().name ?? "");
  useCrumbs([{ label: s.crumb, href: paths.infra() }, { label: name }]);
  const { clusterId } = useCurrentCluster();
  const detail = useQuery(nodeDetailQuery(clusterId, name));
  const insight = useQuery(insightQuery("node", clusterId, name));

  if (detail.isError && !detail.data) {
    return (
      <main className="content">
        <Card className="c12">
          <Empty>{s.node.notFound}</Empty>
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
      <NodeCharts clusterId={clusterId} name={name} system={detail.data?.system} />
      <NodePodsCard clusterId={clusterId} name={name} />
      <NodeSystemCard query={detail} />
    </main>
  );
}
