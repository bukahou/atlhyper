"use client";

/**
 * 总览。最上面：这个集群还有几样数据没收到（有要做的才出现）。出事时：最要紧的那一件（为什么、怎么办、怎么传开的）、受影响的服务；平时：有没有出事、四个数与对外延迟。
 * 下面是对外入口、节点、日志、最近的变更，各取前几行，链到对应的页；最下面是提问框
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { overviewBriefQuery } from "@/queries/insight";
import { useCrumbs } from "@/ui/shell/crumbs";
import { deviceTimeZone } from "@/ui/format/time";
import { CalmHero } from "./_home/CalmHero";
import { AffectedServices, HomeChanges, HomeIngress, HomeLogs, HomeNodes, HomeServices } from "./_home/HomeCards";
import { EnvironmentNotice } from "@/ui/environment/EnvironmentNotice";
import { UnverifiedPlans } from "@/ui/plans/UnverifiedPlans";
import { HomeAsk } from "./_home/HomeAsk";
import { IncidentHero } from "./_home/IncidentHero";
import { RecentIncidents } from "./_home/RecentIncidents";
import { WatchCard } from "./_home/WatchCard";
import { serviceRowsQuery } from "@/queries/services";
import { BlockBoundary } from "@/ui/states/BlockBoundary";

export default function NextHome() {
  const { t } = useI18n();
  useCrumbs([{ label: t.ui.home.crumb }]);
  const { clusterId } = useCurrentCluster();
  const [tz] = useState(deviceTimeZone);
  const brief = useQuery(overviewBriefQuery(clusterId, tz));
  const b = brief.data;
  const incidentId = b?.state === "incident" ? b.incidentId : null;
  const services = useQuery({ ...serviceRowsQuery(clusterId, {}), enabled: !!incidentId });
  const fine = services.data ? services.data.items.filter((x) => x.status.tone === "ok").length : null;
  return (
    <main className="content">
      <BlockBoundary card="c12"><EnvironmentNotice clusterId={clusterId} /></BlockBoundary>
      {b && incidentId ? (
        <>
          <BlockBoundary card="c12"><IncidentHero brief={b} clusterId={clusterId} id={incidentId} fine={fine} /></BlockBoundary>
          <UnverifiedPlans clusterId={clusterId} />
          <BlockBoundary card="c8"><AffectedServices clusterId={clusterId} /></BlockBoundary>
          <BlockBoundary card="c4"><RecentIncidents clusterId={clusterId} className="c4" without={incidentId} /></BlockBoundary>
          <BlockBoundary card="c5"><HomeIngress clusterId={clusterId} className="c5" /></BlockBoundary>
          <BlockBoundary card="c7"><HomeNodes clusterId={clusterId} className="c7" /></BlockBoundary>
          <BlockBoundary card="c5"><HomeLogs clusterId={clusterId} className="c5" /></BlockBoundary>
          <BlockBoundary card="c7"><HomeChanges clusterId={clusterId} className="c7" shown={8} /></BlockBoundary>
        </>
      ) : (
        <>
          <BlockBoundary card="c12"><CalmHero query={brief} /></BlockBoundary>
          <UnverifiedPlans clusterId={clusterId} />
          <BlockBoundary card="c6"><WatchCard query={brief} /></BlockBoundary>
          <BlockBoundary card="c6"><RecentIncidents clusterId={clusterId} className="c6" last7d={b?.calm?.last7d} /></BlockBoundary>
          <BlockBoundary card="c8"><HomeServices clusterId={clusterId} /></BlockBoundary>
          <BlockBoundary card="c4"><HomeChanges clusterId={clusterId} className="c4" shown={5} /></BlockBoundary>
          <BlockBoundary card="c5"><HomeIngress clusterId={clusterId} className="c5" /></BlockBoundary>
          <BlockBoundary card="c7"><HomeNodes clusterId={clusterId} className="c7" /></BlockBoundary>
          <BlockBoundary card="c12"><HomeLogs clusterId={clusterId} className="c12" /></BlockBoundary>
        </>
      )}
      {b && <BlockBoundary card="c12"><HomeAsk brief={b} /></BlockBoundary>}
    </main>
  );
}
