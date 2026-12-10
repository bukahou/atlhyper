"use client";

/**
 * 基础设施的页签：节点、容量，以及 K8s 资源的六组（个数与先打开哪一类由后端给）。
 */
import { useQuery } from "@tanstack/react-query";
import type { ResourceGroup } from "@/api/resources";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { infraSummaryQuery, resourceCountsQuery } from "@/queries/infra";
import { UiLink } from "@/ui/primitives/basic";
import { paths } from "@/ui/paths";

export type InfraTab = "nodes" | "capacity" | ResourceGroup;

export function InfraTabs({ on }: { on: InfraTab }) {
  const { t } = useI18n();
  const s = t.ui.infra.tabs;
  const { clusterId } = useCurrentCluster();
  const counts = useQuery(resourceCountsQuery(clusterId));
  const summary = useQuery(infraSummaryQuery(clusterId));
  const capacity = paths.capacity();

  const tabs: { key: InfraTab; href: string; count?: number }[] = [{ key: "nodes", href: paths.infra(), count: summary.data?.totalNodes }];
  if (capacity) tabs.push({ key: "capacity", href: capacity });
  for (const g of counts.data?.groups ?? []) tabs.push({ key: g.key, href: paths.resources(g.first), count: g.count });

  return (
    <nav className="tabs c12" aria-label={t.ui.infra.title}>
      {tabs.map((tab) => (
        <UiLink key={tab.key} href={tab.href} className={tab.key === on ? "on" : undefined}>
          {s[tab.key]}
          {tab.count !== undefined && <b> {tab.count}</b>}
        </UiLink>
      ))}
    </nav>
  );
}
