"use client";

/**
 * 基础设施的页签：节点、容量，以及 K8s 资源的六组（个数与先打开哪一类由后端给）。
 * 页签里有不是这一轮采到的类时，合计旁标「数不全」，悬停写是哪几类（后端随个数给）。
 */
import { useQuery } from "@tanstack/react-query";
import type { ResourceGroup } from "@/api/resources";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { infraSummaryQuery, resourceCountsQuery } from "@/queries/infra";
import { shortDateTime } from "@/lib/format/time";
import { UiLink } from "@/ui/primitives/basic";
import { useSelectedInView } from "@/ui/hooks/useSelectedInView";
import { Icon } from "@/ui/primitives/icons";
import { paths } from "@/lib/paths";
import { tabGapNote } from "./tab-gaps";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { notFetched } from "@/lib/view-error";

export type InfraTab = "nodes" | "capacity" | ResourceGroup;

export function InfraTabs({ on }: { on: InfraTab }) {
  const { t } = useI18n();
  const s = t.ui.infra.tabs;
  const { clusterId } = useCurrentCluster();
  const counts = useQuery(resourceCountsQuery(clusterId));
  const summary = useQuery(infraSummaryQuery(clusterId));
  const capacity = paths.capacity();

  const tabs: { key: InfraTab; href: string; count?: number; gaps?: string | null }[] = [{ key: "nodes", href: paths.infra(), count: summary.data?.totalNodes ?? undefined }];
  if (capacity) tabs.push({ key: "capacity", href: capacity });
  const kindLabel = (kind: string) => (t.ui.resources.kinds as Record<string, string>)[kind] ?? kind;
  const time = (iso: string) => shortDateTime(iso, new Date());
  for (const g of counts.data?.groups ?? []) {
    tabs.push({ key: g.key, href: paths.resources(g.first), count: g.count, gaps: tabGapNote(g.incomplete, t.ui.infra.tabGaps, kindLabel, time) });
  }

  const strip = useSelectedInView<HTMLElement>(`${on}/${tabs.length}`);
  return (
    <nav ref={strip} className="tabs c12" aria-label={t.ui.shell.nav.infra}>
      {tabs.map((tab) => (
        <UiLink key={tab.key} href={tab.href} className={tab.key === on ? "on" : undefined}>
          {s[tab.key]}
          {tab.count !== undefined && <b> {tab.count}</b>}
          {tab.gaps && (
            <span className="warn" role="img" title={tab.gaps} aria-label={tab.gaps}>
              {" "}
              <Icon name="alert" />
            </span>
          )}
        </UiLink>
      ))}
      {/* 资源的几组由后端给：没取到时说出来，不让页签悄悄少几个 */}
      {notFetched(counts) && <LoadFailed query={counts} line what={t.ui.infra.groupsFailed} />}
    </nav>
  );
}
