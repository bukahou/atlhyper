"use client";

/**
 * 依赖图（/services/map）：按应用与环境分的几个框，要紧的在前；右边是选中的那一块。看哪个环境跟最上面选的。
 * 刚打开时替人选好出问题的第一块，都正常时选最忙的服务；自己点了一块，别的才变暗，再点一下放开。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { ServiceMapView } from "@/api/observe-services";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useI18n } from "@/i18n/context";
import { insightQuery } from "@/queries/insight";
import { serviceMapQuery } from "@/queries/services";
import { fill } from "@/lib/format/template";
import { spanText } from "@/lib/format/time";
import { useEnvGroup } from "@/ui/hooks/useEnvGroup";
import { useNow } from "@/ui/hooks/useNow";
import { uiRangeParams, useUiRange } from "@/ui/hooks/useUiRange";
import { OtherTile, ServiceTile } from "@/ui/identity/Tile";
import { InsightLine } from "@/ui/insight/InsightLine";
import { paths } from "@/lib/paths";
import { Btn, Dot } from "@/ui/primitives/basic";
import { Card, Empty, PageHeader } from "@/ui/primitives/layout";
import { asOfText } from "@/ui/services/as-of";
import type { MapBox } from "@/ui/services/map-layout";
import { ServicesViewSwitch } from "@/ui/services/ServicesViewSwitch";
import { useCrumbs } from "@/ui/shell/crumbs";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { MapBoxCard, type MapSelection } from "./_parts/MapBoxCard";
import { MapHosts } from "./_parts/MapHosts";
import { MapSide } from "./_parts/MapSide";

export default function ServiceMapPage() {
  const { t } = useI18n();
  const s = t.ui.services;
  const g = s.graph;
  useCrumbs([{ label: s.crumb, href: paths.services() }, { label: g.title }]);
  const { clusterId } = useCurrentCluster();
  const [range] = useUiRange();
  const envGroup = useEnvGroup();
  const query = useQuery(serviceMapQuery(clusterId, uiRangeParams(range)));
  const insight = useQuery(insightQuery("map", clusterId, "", envGroup !== null, uiRangeParams(range), { env_group: envGroup ?? "" }));
  return (
    <main className="content">
      <PageHeader className="c12" title={g.title} desc={g.desc} actions={<ServicesViewSwitch current="map" />} />
      <InsightLine query={insight} />
      <QueryBlock signal="traces" query={query} range={range} requireCluster isEmpty={(d) => d.boxes.length === 0} empty={g.empty} skeletonLines={8}>
        {(d) => envGroup !== null && <MapBody graph={d} boxes={d.boxes.filter((b) => envGroup === "" || b.envGroup === envGroup)} />}
      </QueryBlock>
    </main>
  );
}

/** 没点过时看哪一块：出问题的第一块；都正常时是最忙的那个框里最忙的服务 */
function defaultSelection(graph: ServiceMapView, boxes: MapBox[]): MapSelection | null {
  const nodes = new Map(graph.nodes.map((n) => [n.id, n]));
  const own = boxes.flatMap((b) => b.tiles.filter((x) => !x.guest && nodes.get(x.nodeId)?.kind === "service").map((x) => ({ box: b, tile: x, tone: nodes.get(x.nodeId)?.status.tone })));
  const hit = own.find((x) => x.tone === "crit" || x.tone === "warn") ?? own.filter((x) => x.box === boxes[0]).sort((a, b) => (b.tile.rps ?? 0) - (a.tile.rps ?? 0))[0];
  return hit ? { box: hit.box.id, key: hit.tile.key, picked: false } : null;
}

function MapBody({ graph, boxes }: { graph: ServiceMapView; boxes: MapBox[] }) {
  const { t } = useI18n();
  const g = t.ui.services.graph;
  const now = useNow(60_000);
  const asOf = asOfText(graph.window, t.ui.services.asOf, now);
  const [picked, setPicked] = useState<MapSelection | null>(null);
  const [showHosts, setShowHosts] = useState(false);
  const [host, setHost] = useState("");
  const marked = new Set(showHosts ? (graph.hosts.find((x) => x.node === host)?.serviceIds ?? []) : []);
  const boxOf = (sel: MapSelection | null) => boxes.find((b) => b.id === sel?.box && b.tiles.some((x) => x.key === sel.key));
  const selection = boxOf(picked) ? picked : defaultSelection(graph, boxes);
  const box = boxOf(selection);
  const toggle = (id: string, key: string) => setPicked(picked?.box === id && picked.key === key ? null : { box: id, key, picked: true });
  if (boxes.length === 0) {
    return (
      <Card className="c12">
        <Empty>{g.emptyHere}</Empty>
      </Card>
    );
  }
  return (
    <div className="c12 mapgrid">
      <div className="mapboxes">
        {boxes.map((b) => (
          <MapBoxCard key={b.id} graph={graph} box={b} selection={selection} marked={marked} onSelect={(key) => toggle(b.id, key)} />
        ))}
        <div className="legend map-legend">
          <span><ServiceTile of={{ initial: "A", color: 1 }} small />{g.legend.service}</span>
          <span><OtherTile mark="DB" small />{g.legend.other}</span>
          <span><Dot tone="ok" />{g.legend.ok}</span>
          <span><Dot tone="warn" />{g.legend.warn}</span>
          <span><Dot tone="crit" />{g.legend.crit}</span>
          <span><i className="idle" />{fill(g.legend.idle, { span: spanText(graph.idleAfterSeconds, t.ui.time.span) })}</span>
          {asOf && <span className="mut2">{asOf}</span>}
          <Btn small onClick={() => setShowHosts((v) => !v)} expanded={showHosts}>{showHosts ? g.hosts.hide : g.hosts.show}</Btn>
        </div>
        {showHosts && <MapHosts graph={graph} picked={host} onPick={setHost} />}
      </div>
      {box && selection && <MapSide graph={graph} box={box} selection={selection} onSelect={(key) => setPicked({ box: box.id, key, picked: true })} onClose={() => setPicked(null)} />}
    </div>
  );
}
