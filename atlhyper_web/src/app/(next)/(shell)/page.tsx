"use client";

/**
 * 新界面首页（总览）：简报（状态、标题、正文、故障链或全站 P95、建议的问题）、四个数，
 * 下面是服务、对外入口、节点、日志、事件、最近的变更，各取前几行，链到对应的页。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { overviewBriefQuery } from "@/queries/insight";
import { useCrumbs } from "@/ui/shell/crumbs";
import { useRangeLock } from "@/ui/shell/range-lock";
import { deviceTimeZone } from "@/ui/format/time";
import { BriefHero } from "./_home/BriefHero";
import { HomeChanges, HomeIncidents, HomeIngress, HomeLogs, HomeNodes, HomeServices } from "./_home/HomeCards";
import { KpiCards } from "./_home/KpiCards";

export default function NextHome() {
  const { t } = useI18n();
  useCrumbs([{ label: t.ui.home.crumb }]);
  // 各块用自己的时间窗：顶栏的时间范围在这里禁用
  useRangeLock(t.ui.shell.rangeLockedHome);
  const { clusterId } = useCurrentCluster();
  const [tz] = useState(deviceTimeZone);
  const brief = useQuery(overviewBriefQuery(clusterId, tz));
  return (
    <main className="content">
      <BriefHero query={brief} tz={tz} />
      <KpiCards brief={brief.data} pending={brief.isPending} />
      <HomeServices clusterId={clusterId} />
      <HomeIngress clusterId={clusterId} />
      <HomeNodes clusterId={clusterId} />
      <HomeLogs clusterId={clusterId} />
      <HomeIncidents clusterId={clusterId} />
      <HomeChanges clusterId={clusterId} />
    </main>
  );
}
