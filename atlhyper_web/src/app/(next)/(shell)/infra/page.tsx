"use client";

/**
 * 基础设施 · 节点：结论、页签、集群底层、四个数（CPU / 内存 / 磁盘 / Pod）、节点表、不在集群里的机器、硬件健康、按命名空间。
 * 都是 0 级数据（metrics.read），访客也看真实数据。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { infraNodesQuery, infraSummaryQuery } from "@/queries/infra";
import { insightQuery } from "@/queries/insight";
import { InfraTabs } from "@/ui/infra/InfraTabs";
import { InsightLine } from "@/ui/insight/InsightLine";
import { PageHeader } from "@/ui/primitives/layout";
import { useCrumbs } from "@/ui/shell/crumbs";
import { HardwareCard } from "./_parts/HardwareCard";
import { InfraStats } from "./_parts/InfraStats";
import { NamespacesCard } from "./_parts/NamespacesCard";
import { MachinesCard } from "./_parts/MachinesCard";
import { NodesCard } from "./_parts/NodesCard";
import { PlatformCard } from "./_parts/PlatformCard";
import { BlockBoundary } from "@/ui/states/BlockBoundary";

export default function InfraPage() {
  const { t } = useI18n();
  const s = t.ui.infra;
  useCrumbs([{ label: s.crumb }]);
  const { clusterId } = useCurrentCluster();
  const summary = useQuery(infraSummaryQuery(clusterId));
  const nodes = useQuery(infraNodesQuery(clusterId));
  const insight = useQuery(insightQuery("infra", clusterId));

  return (
    <main className="content">
      <InfraTabs on="nodes" />
      <PageHeader className="c12" title={s.nodesTitle} desc={s.nodesDesc} />
      <InsightLine query={insight} />
      <PlatformCard />
      <BlockBoundary card="c12"><InfraStats query={summary} /></BlockBoundary>
      <NodesCard query={nodes} summary={summary.data} />
      <MachinesCard />
      <HardwareCard />
      <NamespacesCard query={summary} />
    </main>
  );
}
