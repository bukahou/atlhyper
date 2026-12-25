"use client";

/**
 * 总览。出事时：最要紧的那一件（为什么、怎么办、怎么传开的）、受影响的服务；平时：简报与四个数。
 * 下面是对外入口、节点、日志、最近的变更，各取前几行，链到对应的页；最下面是提问框
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { overviewBriefQuery } from "@/queries/insight";
import { useCrumbs } from "@/ui/shell/crumbs";
import { deviceTimeZone } from "@/ui/format/time";
import { BriefHero } from "./_home/BriefHero";
import { AffectedServices, HomeChanges, HomeIncidents, HomeIngress, HomeLogs, HomeNodes, HomeServices } from "./_home/HomeCards";
import { UnverifiedPlans } from "@/ui/plans/UnverifiedPlans";
import { HomeAsk } from "./_home/HomeAsk";
import { IncidentHero } from "./_home/IncidentHero";
import { serviceRowsQuery } from "@/queries/services";
import { KpiCards } from "./_home/KpiCards";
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
      {b && incidentId ? (
        <>
          <BlockBoundary card="c12"><IncidentHero brief={b} clusterId={clusterId} id={incidentId} fine={fine} /></BlockBoundary>
          <UnverifiedPlans clusterId={clusterId} />
          <BlockBoundary card="c8"><AffectedServices clusterId={clusterId} /></BlockBoundary>
          <BlockBoundary card="c4"><HomeIncidents clusterId={clusterId} className="c4" /></BlockBoundary>
        </>
      ) : (
        <>
          <BlockBoundary card="c12"><BriefHero query={brief} tz={tz} /></BlockBoundary>
          <BlockBoundary card="c12"><KpiCards brief={b} pending={brief.isPending} error={brief.error} /></BlockBoundary>
          <UnverifiedPlans clusterId={clusterId} />
          <BlockBoundary card="c7"><HomeServices clusterId={clusterId} /></BlockBoundary>
        </>
      )}
      <BlockBoundary card="c5"><HomeIngress clusterId={clusterId} /></BlockBoundary>
      <BlockBoundary card={incidentId ? "c7" : "c5"}><HomeNodes clusterId={clusterId} className={incidentId ? "c7" : "c5"} /></BlockBoundary>
      <BlockBoundary card={incidentId ? "c5" : "c4"}><HomeLogs clusterId={clusterId} className={incidentId ? "c5" : "c4"} /></BlockBoundary>
      {!incidentId && <BlockBoundary card="c3"><HomeIncidents clusterId={clusterId} /></BlockBoundary>}
      <BlockBoundary card={incidentId ? "c7" : "c12"}><HomeChanges clusterId={clusterId} className={incidentId ? "c7" : "c12"} /></BlockBoundary>
      {b && <BlockBoundary card="c12"><HomeAsk brief={b} /></BlockBoundary>}
    </main>
  );
}
