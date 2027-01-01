"use client";

/** 这条请求经过了谁：从左到右按调用的先后；线越粗等得越久。最慢的那一块黄框，出错的红框 */
import type { TraceFlow } from "@/types/model/apm";
import { useI18n } from "@/i18n/context";
import { useMeasuredWidth } from "@/ui/charts/useMeasuredWidth";
import { msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import type { ShownIdentity } from "@/ui/identity/directory";
import { OtherTile, ServiceTile } from "@/ui/identity/Tile";
import { useIdentityTitle } from "@/ui/identity/ServiceName";
import { boxLayout, linkPath, linkWidth, type LayoutSize } from "@/ui/services/map-layout";

const SIZE: LayoutSize = { minWidth: 98, maxWidth: 150, height: 32, compactHeight: 28, gapX: 26, gapY: 8, compactGapY: 6, left: 2, top: 4, bottom: 8 };

export function PathCard({ path, services }: { path: TraceFlow["path"]; services: ShownIdentity[] }) {
  const { t } = useI18n();
  const d = t.ui.traces.detail;
  const [ref, room] = useMeasuredWidth();
  const titleOf = useIdentityTitle();
  const layout = boxLayout({ columns: Math.max(1, path.columns), tiles: path.nodes }, room, SIZE);
  const longest = Math.max(0, ...path.links.map((l) => l.ms));
  return (
    <section className="card pad">
      <h2 className="card-t">{d.path}</h2>
      <div ref={ref} className="mbox-scroll">
        {room > 0 && (
          <div className="mbox-in" style={{ width: layout.width, height: layout.height }}>
            <svg className="path-links" width={layout.width} height={layout.height} aria-hidden="true">
              {path.links.map((l) => {
                const line = linkPath(layout, l.source, l.target);
                return line && (
                  <g key={`${l.source}>${l.target}`} className="mlink">
                    <path d={line.line} strokeWidth={linkWidth(l.ms, longest)} />
                    <path className="tip" d={line.arrow} />
                  </g>
                );
              })}
            </svg>
            {path.nodes.map((n) => {
              const service = n.kind === "service" ? services[n.service] : undefined;
              const calls = path.links.filter((l) => l.target === n.key);
              const waited = calls.length > 0 ? fill(d.pathCalls, { n: calls.reduce((sum, l) => sum + l.count, 0), ms: msText(calls.reduce((sum, l) => sum + l.ms, 0), t.ui.services.units) }) : "";
              const name = service?.short ?? (n.kind === "database" ? (d.databases[n.target] ?? n.target) : n.target || d.external);
              return (
                <span key={n.key} className={`mtile${n.failed ? " crit" : n.slowest ? " warn" : ""}`} style={{ left: layout.at[n.key].x, top: layout.at[n.key].y, width: layout.tileWidth, height: layout.tileHeight }} title={[service ? titleOf(service) : name, waited].filter(Boolean).join("\n")}>
                  {service ? <ServiceTile of={service} small /> : <OtherTile mark={n.mark} small />}
                  <span><b>{name}</b></span>
                </span>
              );
            })}
          </div>
        )}
      </div>
    </section>
  );
}
