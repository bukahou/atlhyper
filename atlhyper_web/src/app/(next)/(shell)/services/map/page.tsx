"use client";

/**
 * 依赖图（/services/map）：四层的图（入口 / 网关与前端 / 业务 / 数据）与右侧选中方块的详情。
 * 默认选中有问题的第一个服务，没有时选第一个服务。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useNow } from "@/ui/hooks/useNow";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { insightQuery } from "@/queries/insight";
import { serviceMapQuery } from "@/queries/services";
import { InsightLine } from "@/ui/insight/InsightLine";
import { Btn } from "@/ui/primitives/basic";
import { Card, PageHeader } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { useCrumbs } from "@/ui/shell/crumbs";
import { ServicesViewSwitch } from "@/ui/services/ServicesViewSwitch";
import { paths } from "@/ui/paths";
import { MapCanvas } from "./_parts/MapCanvas";
import { uiRangeParams, useUiRange } from "@/ui/hooks/useUiRange";
import { MapSide } from "./_parts/MapSide";
import { MapHosts } from "./_parts/MapHosts";
import { fill } from "@/ui/format/template";
import { spanText } from "@/ui/format/time";
import { asOfText } from "@/ui/services/as-of";

export default function ServiceMapPage() {
  const { t } = useI18n();
  const s = t.ui.services;
  const g = s.graph;
  useCrumbs([{ label: s.crumb, href: paths.services() }, { label: g.title }]);
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const now = useNow(60_000);
  const query = useQuery(serviceMapQuery(clusterId, uiRangeParams(range)));
  const insight = useQuery(insightQuery("map", clusterId, "", true, uiRangeParams(range)));
  const asOf = asOfText(query.data?.window, s.asOf, now);
  const [picked, setPicked] = useState("");
  const nodes = query.data?.nodes ?? [];
  const fallback = (nodes.find((n) => n.kind === "service" && (n.status.tone === "crit" || n.status.tone === "warn")) ?? nodes.find((n) => n.kind === "service"))?.id ?? "";
  const selected = picked || fallback;
  // 「显示所在节点」默认关；点一个节点时图上标出它上面的服务
  const [showHosts, setShowHosts] = useState(false);
  const [host, setHost] = useState("");
  const highlight = new Set(showHosts ? (query.data?.hosts.find((x) => x.node === host)?.serviceIds ?? []) : []);
  return (
    <main className="content">
      <PageHeader
        className="c12"
        title={g.title}
        desc={g.desc}
        actions={
          <ServicesViewSwitch current="map" />
        }
      />
      <InsightLine query={insight} />
      <Card className="c12 mapcard">
        <QueryBlock signal="traces" query={query} range={range} requireCluster isEmpty={(d) => d.nodes.length === 0} empty={g.empty}>
          {(d) => (
            <>
              <MapCanvas graph={d} selected={selected} onSelect={setPicked} highlight={highlight} />
              <div className="legend" style={{ padding: "0 16px 14px" }}>
                <span><i />{g.legend.ok}</span>
                <span><i className="warn" />{g.legend.warn}</span>
                <span><i className="crit" />{g.legend.crit}</span>
                <span><i className="idle" />{fill(g.legend.idle, { span: spanText(d.idleAfterSeconds, t.ui.time.span) })}</span>
                <span className="mut2">{g.legend.hint}{asOf && ` · ${asOf}`}</span>
                <Btn small onClick={() => setShowHosts((v) => !v)}>{showHosts ? g.hosts.hide : g.hosts.show}</Btn>
              </div>
              {showHosts && <MapHosts graph={d} picked={host} onPick={setHost} />}
            </>
          )}
        </QueryBlock>
      </Card>
      {query.data && <MapSide graph={query.data} selected={selected} />}
    </main>
  );
}
