"use client";

/**
 * 依赖图上的一个框：一个应用在一组环境里。方块、线、先后、第几列都是后端给的，这里只画。
 * 线越粗请求越多；点了一个方块，和它没有直接来往的变暗。
 */
import type { ServiceMapView } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { useMeasuredWidth } from "@/ui/charts/useMeasuredWidth";
import { EnvTag } from "@/ui/identity/ServiceName";
import { Dot, Tag } from "@/ui/primitives/basic";
import { useEnvGroupName } from "@/ui/shell/EnvSwitch";
import { boxLayout, linkPath, linkWidth, type MapBox } from "@/ui/services/map-layout";
import { MapTileButton } from "./MapTileButton";

export interface MapSelection {
  /** 选中的那一块（框的编号与方块的键） */
  box: string;
  key: string;
  /** 自己点的才把别的变暗；刚打开时替人选好的不变暗 */
  picked: boolean;
}

interface MapBoxCardProps {
  graph: ServiceMapView;
  box: MapBox;
  selection: MapSelection | null;
  onSelect: (key: string) => void;
  /** 标出来的方块（所在节点上的服务） */
  marked: ReadonlySet<string>;
}

export function MapBoxCard({ graph, box, selection, onSelect, marked }: MapBoxCardProps) {
  const { t } = useI18n();
  const s = t.ui.services.graph;
  const [ref, room] = useMeasuredWidth();
  const layout = boxLayout(box, room);
  const nodes = new Map(graph.nodes.map((n) => [n.id, n]));
  const busiest = Math.max(0, ...box.links.map((l) => l.rps ?? 0));
  const here = selection?.box === box.id ? selection.key : null;
  const near = new Set([here, ...box.links.flatMap((l) => (l.source === here ? [l.target] : l.target === here ? [l.source] : []))]);
  const dims = selection?.picked === true;
  const services = box.tiles.filter((x) => !x.guest && nodes.get(x.nodeId)?.kind === "service").length;
  return (
    <section className={`mbox${box.columns <= 2 ? " half" : ""}`} ref={ref} aria-label={box.title}>
      <div className="mbox-scroll">
        <div className="mbox-in" style={{ width: layout.width > room ? layout.width : "100%", height: layout.height }}>
          <header>
            {(box.tone === "crit" || box.tone === "warn") && <Dot tone={box.tone} />}
            <h2>{box.title || (box.outside ? t.ui.identity.outside : t.ui.identity.noApp)}</h2>
            <BoxEnv box={box} />
            {box.outside && box.title && <Tag line>{t.ui.identity.outside}</Tag>}
            <span className="mut2 sm">{fill(s.services, { n: services })}</span>
          </header>
          {room > 0 && (
            <>
              <svg width={layout.width} height={layout.height} aria-hidden="true">
                {box.links.map((l) => {
                  const path = linkPath(layout, l.source, l.target);
                  const edge = graph.edges[l.edge];
                  if (!path || !edge) return null;
                  const on = here !== null && (l.source === here || l.target === here);
                  // 出事的那条路（入口一路到源头）与出问题的调用画红的、流动；只是失败偏多的画黄的；最近没有调用的画虚线
                  const hot = edge.onIncidentPath || edge.tone === "crit";
                  const tone = hot ? " crit" : edge.tone === "warn" ? " warn" : on ? " on" : "";
                  return (
                    <g key={`${l.source}>${l.target}`} className={`mlink${tone}${edge.idle ? " idle" : ""}${dims && !on ? " dim" : ""}`}>
                      <path d={path.line} strokeWidth={linkWidth(l.rps, busiest)} />
                      {hot && <path className="flow" d={path.line} />}
                      <path className="tip" d={path.arrow} />
                    </g>
                  );
                })}
              </svg>
              {box.tiles.map((tile) => {
                const node = nodes.get(tile.nodeId);
                if (!node) return null;
                return (
                  <MapTileButton
                    key={tile.key}
                    tile={tile}
                    node={node}
                    layout={layout}
                    selected={tile.key === here || marked.has(tile.nodeId)}
                    dim={dims && !near.has(tile.key)}
                    onSelect={() => onSelect(tile.key)}
                  />
                );
              })}
            </>
          )}
        </div>
      </div>
    </section>
  );
}

/** 框的环境：里面的服务写的是同一个名字时写它；都没有写的照实说；写法不一（production 与 prod）时写这一组的名字 */
function BoxEnv({ box }: { box: MapBox }) {
  const nameOf = useEnvGroupName();
  if (box.environments.length === 1) return <EnvTag of={{ environment: box.environments[0], envGroup: box.envGroup, unlabeled: box.environments[0] === "" }} />;
  return <EnvTag of={{ environment: nameOf(box.envGroup), envGroup: box.envGroup, unlabeled: false }} />;
}
