"use client";

/**
 * 总览。最上面：现在有没有事，紧跟着是提问框（出事时说最要紧的那一件，现成的问题问的也是它）；
 * 再下面是值得看一眼的（没有就不出现）、应用与机器、最近出过的事与变更。这一页一直列全部环境
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { overviewBriefQuery } from "@/queries/insight";
import { useCrumbs } from "@/ui/shell/crumbs";
import { deviceTimeZone } from "@/ui/format/time";
import { EnvironmentNotice } from "@/ui/environment/EnvironmentNotice";
import { UnverifiedPlans } from "@/ui/plans/UnverifiedPlans";
import { BlockBoundary } from "@/ui/states/BlockBoundary";
import { CalmHero } from "./_home/CalmHero";
import { HomeApps } from "./_home/HomeApps";
import { HomeAsk } from "./_home/HomeAsk";
import { HomeChanges } from "./_home/HomeChanges";
import { HomeMachines } from "./_home/HomeMachines";
import { IncidentHero } from "./_home/IncidentHero";
import { RecentIncidents } from "./_home/RecentIncidents";
import { WatchCard } from "./_home/WatchCard";

export default function NextHome() {
  const { t } = useI18n();
  useCrumbs([{ label: t.ui.home.crumb }]);
  const { clusterId } = useCurrentCluster();
  const [tz] = useState(deviceTimeZone);
  const brief = useQuery(overviewBriefQuery(clusterId, tz));
  const b = brief.data;
  const incidentId = b?.state === "incident" ? b.incidentId : null;
  return (
    <main className="content wide">
      <BlockBoundary card="c12">
        {b && incidentId ? <IncidentHero brief={b} clusterId={clusterId} id={incidentId} /> : <CalmHero query={brief}><HomeAsk brief={b} /></CalmHero>}
      </BlockBoundary>
      <BlockBoundary card="c12"><EnvironmentNotice clusterId={clusterId} /></BlockBoundary>
      <UnverifiedPlans clusterId={clusterId} />
      <BlockBoundary card="c12"><WatchCard query={brief} /></BlockBoundary>
      <BlockBoundary card="c7"><HomeApps clusterId={clusterId} className="c7 home-apps" /></BlockBoundary>
      <BlockBoundary card="c5"><HomeMachines clusterId={clusterId} className="c5 home-machines" /></BlockBoundary>
      <BlockBoundary card="c5"><RecentIncidents clusterId={clusterId} className="c5" last7d={b?.calm?.last7d} without={incidentId ?? ""} /></BlockBoundary>
      <BlockBoundary card="c7"><HomeChanges clusterId={clusterId} className="c7" shown={5} /></BlockBoundary>
    </main>
  );
}
