"use client";

/**
 * 基础设施 · 节点与机器：页签、结论、K8s 节点与外面的机器一张表（有事的在前）、集群底层、四个数（CPU / 内存 / 磁盘 / Pod）、按命名空间。
 * 都是 0 级数据（metrics.read），访客也看真实数据。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { infraSummaryQuery } from "@/queries/infra";
import { insightQuery } from "@/queries/insight";
import { InfraTabs } from "@/ui/infra/InfraTabs";
import { InsightLine } from "@/ui/insight/InsightLine";
import { PageHeader } from "@/ui/primitives/layout";
import { useCrumbs } from "@/ui/shell/crumbs";
import { InfraStats } from "./_parts/InfraStats";
import { NamespacesCard } from "./_parts/NamespacesCard";
import { MachinesTable } from "./_parts/MachinesTable";
import { PlatformCard } from "./_parts/PlatformCard";
import { BlockBoundary } from "@/ui/states/BlockBoundary";

export default function InfraPage() {
  const { t } = useI18n();
  const s = t.ui.infra;
  useCrumbs([{ label: t.ui.shell.nav.infra }]);
  const { clusterId } = useCurrentCluster();
  const summary = useQuery(infraSummaryQuery(clusterId));
  const insight = useQuery(insightQuery("infra", clusterId));

  return (
    <main className="content">
      <InfraTabs on="nodes" />
      <PageHeader className="c12" title={s.nodesTitle} desc={s.nodesDesc} />
      <InsightLine query={insight} />
      <MachinesTable clusterId={clusterId} unheard={summary.data?.nodeMetricsOverdue ?? false} />
      <PlatformCard />
      <BlockBoundary card="c12"><InfraStats query={summary} /></BlockBoundary>
      <NamespacesCard query={summary} />
    </main>
  );
}
