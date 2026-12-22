"use client";

/**
 * 依赖图本体：四列方块与曲线。方块的颜色、线亮不亮都按后端给的状态；位置由 map-layout 排。点方块选中它（右侧看详情）。
 */
import type { ServiceMapView } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { msText, rpsText } from "@/ui/format/number";
import { MAP_NODE, MAP_TEXT, fitMapText, mapEdgePath, mapLayout } from "@/ui/services/map-layout";
import { distinguishText } from "@/ui/services/distinguish";

/** 方块里两行字的字号（与 .mt1 / .mt2 一致，截短按它算） */
const NAME_SIZE = 12.5;
const SUB_SIZE = 11;

const toneClass = (t: string) => (t === "warn" || t === "crit" ? t : "");

export function MapCanvas({ graph, selected, onSelect, highlight }: { graph: ServiceMapView; selected: string; onSelect: (id: string) => void; highlight?: ReadonlySet<string> }) {
  const { t } = useI18n();
  const s = t.ui.services;
  const g = s.graph;
  const layout = mapLayout(graph.nodes);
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
      <svg viewBox={`0 0 ${layout.width} ${layout.height}`} role="img" aria-label={g.aria}>
        {layout.cols.map((c) => (
          <text key={c.tier} className="mcol" x={c.x} y={28}>
            {g.cols[c.tier]}
          </text>
        ))}
        {graph.edges.map((e) => {
          const d = mapEdgePath(layout, e.source, e.target);
          if (!d) return null;
          // 出事的那条路径（入口一路到源头）与目标有异常的线都要亮；最近没调用的（不再沿它传风险、归组）画虚线
          const hot = e.onIncidentPath || e.tone === "crit" || e.tone === "warn";
          return (
            <g key={`${e.source}>${e.target}`}>
              <path className={`me${hot ? " c" : ""}${e.idle ? " idle" : ""}`} d={d} />
              {hot && <path className="me f flow" d={d} />}
            </g>
          );
        })}
        {graph.nodes.map((n) => {
          const p = layout.pos[n.id];
          if (!p) return null;
          const tone = toneClass(n.status.tone);
          return (
            <g key={n.id} role="button" tabIndex={0} aria-label={n.name} onClick={() => onSelect(n.id)} onKeyDown={(ev) => (ev.key === "Enter" || ev.key === " ") && onSelect(n.id)} style={{ cursor: "pointer" }}>
              <title>{[n.name, sub(n)].filter(Boolean).join("\n")}</title>
              <rect className={`mn ${n.incidentId ? "crit" : tone}${n.id === selected || highlight?.has(n.id) ? " sel" : ""}`} x={p.x} y={p.y} width={MAP_NODE.width} height={MAP_NODE.height} rx={10} />
              <circle className={`md ${tone}`} cx={p.x + 16} cy={p.y + 17} r={3.5} />
              <text className="mt1" x={p.x + MAP_TEXT.left} y={p.y + (sub(n) ? 21 : 27)}>
                {fitMapText(n.name, NAME_SIZE)}
              </text>
              {sub(n) && (
                <text className="mt2" x={p.x + MAP_TEXT.left} y={p.y + 36}>
                  {fitMapText(sub(n), SUB_SIZE)}
                </text>
              )}
            </g>
          );
        })}
      </svg>
    </div>
  );
}
