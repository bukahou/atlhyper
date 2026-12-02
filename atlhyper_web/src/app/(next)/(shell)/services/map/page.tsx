"use client";

/**
 * 依赖图（/services/map）：四层的图（入口 / 网关与前端 / 业务 / 数据）与右侧选中方块的详情。
 * 默认选中有问题的第一个服务，没有时选第一个服务。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { insightQuery } from "@/queries/insight";
import { serviceMapQuery } from "@/queries/services";
import { InsightLine } from "@/ui/insight/InsightLine";
import { UiLink } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { Card, PageHeader } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/ui/paths";
import { MapCanvas } from "./_parts/MapCanvas";
import { uiRangeParams, useUiRange } from "@/ui/hooks/useUiRange";
import { MapSide } from "./_parts/MapSide";

export default function ServiceMapPage() {
  const { t } = useI18n();
  const s = t.ui.services;
  const g = s.graph;
  useCrumbs([{ label: s.crumb, href: paths.services() }, { label: g.title }]);
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const query = useQuery(serviceMapQuery(clusterId, uiRangeParams(range)));
  const insight = useQuery(insightQuery("map", clusterId));
  const [picked, setPicked] = useState("");
  const nodes = query.data?.nodes ?? [];
  const fallback = (nodes.find((n) => n.kind === "service" && (n.status.tone === "crit" || n.status.tone === "warn")) ?? nodes.find((n) => n.kind === "service"))?.id ?? "";
  const selected = picked || fallback;
  return (
    <main className="content">
      <PageHeader
        className="c12"
        title={g.title}
        desc={g.desc}
        actions={
          <span className="seg">
            <UiLink href={paths.services()}>
              <Icon name="list" />
              {s.list}
            </UiLink>
            <UiLink href={paths.serviceMap()} className="on">
              <Icon name="graph" />
              {s.map}
            </UiLink>
          </span>
        }
      />
      <InsightLine query={insight} />
      <Card className="c9 mapcard">
        <QueryBlock signal="traces" query={query} requireCluster isEmpty={(d) => d.nodes.length === 0} empty={g.empty}>
          {(d) => (
            <>
              <MapCanvas graph={d} selected={selected} onSelect={setPicked} />
              <div className="legend" style={{ padding: "0 16px 14px" }}>
                <span><i />{g.legend.ok}</span>
                <span><i className="warn" />{g.legend.warn}</span>
                <span><i className="crit" />{g.legend.crit}</span>
                <span className="mut2">{g.legend.hint}</span>
              </div>
            </>
          )}
        </QueryBlock>
      </Card>
      {query.data && <MapSide graph={query.data} selected={selected} />}
    </main>
  );
}
