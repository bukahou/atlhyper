"use client";

/**
 * 新界面首页（总览）：简报（状态、标题、正文、故障链或全站 P95、建议的问题）、四个数，
 * 有执行结果待核实的改动时写在四个数下面；下面是服务、对外入口、节点、日志、事件、最近的变更，各取前几行，链到对应的页。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { overviewBriefQuery } from "@/queries/insight";
import { useCrumbs } from "@/ui/shell/crumbs";
import { deviceTimeZone } from "@/ui/format/time";
import { BriefHero } from "./_home/BriefHero";
import { HomeChanges, HomeIncidents, HomeIngress, HomeLogs, HomeNodes, HomeServices } from "./_home/HomeCards";
import { UnverifiedPlans } from "@/ui/plans/UnverifiedPlans";
import { KpiCards } from "./_home/KpiCards";
import { BlockBoundary } from "@/ui/states/BlockBoundary";

export default function NextHome() {
  const { t } = useI18n();
  useCrumbs([{ label: t.ui.home.crumb }]);
  const { clusterId } = useCurrentCluster();
  const [tz] = useState(deviceTimeZone);
  const brief = useQuery(overviewBriefQuery(clusterId, tz));
  return (
    <main className="content">
      <BlockBoundary card="c12"><BriefHero query={brief} tz={tz} /></BlockBoundary>
      <BlockBoundary card="c12"><KpiCards brief={brief.data} pending={brief.isPending} error={brief.error} /></BlockBoundary>
      <UnverifiedPlans clusterId={clusterId} />
      <BlockBoundary card="c7"><HomeServices clusterId={clusterId} /></BlockBoundary>
      <BlockBoundary card="c5"><HomeIngress clusterId={clusterId} /></BlockBoundary>
      <BlockBoundary card="c5"><HomeNodes clusterId={clusterId} /></BlockBoundary>
      <BlockBoundary card="c4"><HomeLogs clusterId={clusterId} /></BlockBoundary>
      <BlockBoundary card="c3"><HomeIncidents clusterId={clusterId} /></BlockBoundary>
      <BlockBoundary card="c12"><HomeChanges clusterId={clusterId} /></BlockBoundary>
    </main>
  );
}
