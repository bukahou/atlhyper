"use client";

/**
 * 设置 · 集群 · 入口路径：上半是后端从路由与网关对象推出来的（只读），下半是声明的、网关之前的共用组件（可加、可删）。
 * 与本页其余部分同一个权限（clusters.manage）：没有时整页演示数据，按钮锁定。
 * 集群从页面的集群卡片里选（默认顶栏当前的集群）；可选的工作负载、种类与上限都由后端给。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { ClusterRegistryItem } from "@/api/cluster-registry";
import type { EntryPathView } from "@/api/entry-path";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useI18n } from "@/i18n/context";
import { MOCK_ENTRY_PATH } from "@/mock/entry-path";
import { entryPathQuery } from "@/queries/entry-path";
import { fill } from "@/lib/format/template";
import { FoldCard } from "@/ui/primitives/FoldCard";
import { Card } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { EntryPathDeclared } from "./EntryPathDeclared";
import { EntryPathDerived } from "./EntryPathDerived";

export function EntryPathSection({ clusters, real }: { clusters: ClusterRegistryItem[]; real: boolean }) {
  const { t } = useI18n();
  const e = t.ui.clusters.entryPath;
  const { clusterId: current } = useCurrentCluster();
  const [picked, setPicked] = useState("");
  const ids = clusters.map((c) => c.clusterId);
  const clusterId = ids.includes(picked) ? picked : ids.includes(current) ? current : (ids[0] ?? "");
  const query = useQuery(entryPathQuery(clusterId, real));

  const picker =
    clusters.length > 1 ? (
      <select className="input sel" value={clusterId} onChange={(ev) => setPicked(ev.target.value)} aria-label={e.cluster}>
        {clusters.map((c) => (
          <option key={c.clusterId} value={c.clusterId}>
            {c.name || c.clusterId}
          </option>
        ))}
      </select>
    ) : (
      <span>{e.aside}</span>
    );
  const body = (v: EntryPathView) => (
    <div className="card-bd entry">
      <p className="sm mut">{e.lead}</p>
      {clusters.length > 1 && picker}
      <EntryPathDerived derived={v.derived} />
      <EntryPathDeclared view={v} clusterId={clusterId} real={real} />
    </div>
  );
  // 很少动的一块：取到了收成一行，写明有几样；没取到、还没有集群时照常摊开说
  const view = real ? query.data : MOCK_ENTRY_PATH;
  if (clusterId !== "" && view) {
    return (
      <FoldCard title={e.title} summary={fill(e.summary, { gateways: view.derived.gateways.length + view.derived.ingresses.length, declared: view.declared.length })}>
        {body(view)}
      </FoldCard>
    );
  }
  return (
    <Card title={e.title} aside={picker}>
      {clusterId === "" ? (
        // 还没有集群：照样渲染，说明这一节做什么
        <div className="card-bd">
          <p className="sm mut">{e.lead}</p>
        </div>
      ) : (
        <QueryBlock query={query}>{body}</QueryBlock>
      )}
    </Card>
  );
}
