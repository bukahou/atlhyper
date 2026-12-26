"use client";

/**
 * 依赖图本体：四列方块与曲线。方块的颜色、线亮不亮都按后端给的状态；位置由 map-layout 按实际大小排（字不随图缩小）。点方块选中它（下面看详情）。
 */
import { useSyncExternalStore } from "react";
import type { ServiceMapView } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { msText, rpsText } from "@/ui/format/number";
import { MAP_NODE, MAP_TEXT, fitMapText, wrapMapText, mapEdgePath, mapLayout } from "@/ui/services/map-layout";
import { useMeasuredWidth } from "@/ui/charts/useMeasuredWidth";
import { distinguishText, mapNodeName } from "@/ui/services/distinguish";

/** 方块里两行字的字号（与 .mt1 / .mt2 一致，截短按它算） */
const NAME_SIZE = 12.5;
const SUB_SIZE = 12;
/** 图以外的部分占的高度：顶栏、标题、那句结论、图例、下面选中的那一块。其余都给图 */
const AROUND = 520;

const onResize = (changed: () => void) => {
  window.addEventListener("resize", changed);
  return () => window.removeEventListener("resize", changed);
};

const toneClass = (t: string) => (t === "warn" || t === "crit" ? t : "");

export function MapCanvas({ graph, selected, onSelect, highlight }: { graph: ServiceMapView; selected: string; onSelect: (id: string) => void; highlight?: ReadonlySet<string> }) {
  const { t } = useI18n();
  const s = t.ui.services;
  const g = s.graph;
  const [box, width] = useMeasuredWidth();
  const viewport = useSyncExternalStore(onResize, () => window.innerHeight, () => 0);
  const layout = mapLayout(graph.nodes, { width, height: viewport - AROUND });
  const textWidth = layout.nodeWidth - MAP_TEXT.left - MAP_TEXT.right;
  // 第二行：同名的服务先标靠什么分开（后端给），再是请求量与 P95
  const sub = (n: ServiceMapView["nodes"][number]) => {
    if (n.kind === "entry") return "";
    const rps = rpsText(n.rps, s.units.perSec);
    if (n.kind !== "service") return rps;
    const tag = distinguishText(n, s);
    return `${tag ? `${tag} · ` : ""}${rps} · ${msText(n.p95Ms, s.units)}`;
  };
  return (
    <div className="mapwrap">
      <div ref={box} />
      {width > 0 && (
        <svg width={layout.width} height={layout.height} role="img" aria-label={g.aria}>
          {layout.cols.map((c) => (
            <text key={c.tier} className="mcol" x={c.x} y={16}>
              {g.cols[c.tier]}
            </text>
          ))}
          {graph.edges.map((e) => {
            const d = mapEdgePath(layout, e.source, e.target);
            if (!d) return null;
            // 出事的那条路径（入口一路到源头）与出问题的线画红的、流动；只是失败偏多的画黄的；最近没调用的（不再沿它传风险、归组）画虚线
            const hot = e.onIncidentPath || e.tone === "crit";
            return (
              <g key={`${e.source}>${e.target}`}>
                <path className={`me${hot ? " c" : e.tone === "warn" ? " w" : ""}${e.idle ? " idle" : ""}`} d={d} />
                {hot && <path className="me f flow" d={d} />}
              </g>
            );
          })}
          {graph.nodes.map((n) => {
            const p = layout.pos[n.id];
            if (!p) return null;
            const tone = toneClass(n.status.tone);
          const name = mapNodeName(n, g.randomDb);
          const nameLines = sub(n) ? [fitMapText(name, NAME_SIZE, textWidth)] : wrapMapText(name, NAME_SIZE, textWidth);
            return (
              <g key={n.id} role="button" tabIndex={0} aria-label={mapNodeName(n, g.randomDb)} onClick={() => onSelect(n.id)} onKeyDown={(ev) => (ev.key === "Enter" || ev.key === " ") && onSelect(n.id)} style={{ cursor: "pointer" }}>
                <title>{[n.randomDatabase ? `${mapNodeName(n, g.randomDb)}\n${n.name}` : n.name, sub(n)].filter(Boolean).join("\n")}</title>
                <rect className={`mn ${n.incidentId ? "crit" : tone}${n.id === selected || highlight?.has(n.id) ? " sel" : ""}`} x={p.x} y={p.y} width={layout.nodeWidth} height={MAP_NODE.height} rx={10} />
                <circle className={`md ${tone}`} cx={p.x + 16} cy={p.y + 17} r={3.5} />
                {nameLines.map((line, i) => (
                  <text key={i} className="mt1" x={p.x + MAP_TEXT.left} y={p.y + (sub(n) || nameLines.length > 1 ? 21 : 27) + i * 15}>
                    {line}
                  </text>
                ))}
                {sub(n) && (
                  <text className="mt2" x={p.x + MAP_TEXT.left} y={p.y + 36}>
                    {fitMapText(sub(n), SUB_SIZE, textWidth)}
                  </text>
                )}
              </g>
            );
          })}
        </svg>
      )}
    </div>
  );
}
