"use client";

/** 几个读数的仪表：有哪几样、画到几成、是什么颜色由后端给；几个实例都有的写占得最满的那一个 */
import type { MiddlewareSystem } from "@/api/middleware";
import { useI18n } from "@/i18n/context";
import { Gauge } from "@/ui/infra/Gauge";
import { Tiles } from "@/ui/infra/Tile";
import { toneOf } from "@/ui/middleware/SystemsTable";
import { gaugeFigure, gaugeLines } from "@/ui/middleware/texts";
import { Tag } from "@/ui/primitives/basic";
import { StaleMark } from "@/ui/states/Stale";

export function SystemGauges({ system: x }: { system: MiddlewareSystem }) {
  const { t } = useI18n();
  const s = t.ui.middleware;
  const units = t.ui.services.units;
  if (x.gauges.length === 0) return null;
  return (
    <div className={`${x.storage ? "c7" : "c12"} mg mw-gauges`}>
      <StaleMark signal="metrics">
        <Tiles className="gauges" cols={`repeat(${x.gauges.length},minmax(0,1fr))`}>
          {x.gauges.map((g) => {
            const tone = g.tone === "ok" ? "" : toneOf(g.tone);
            return (
              <Gauge
                key={g.key}
                g={{
                  metric: g.key, title: s.gauges.names[g.key] ?? g.key, size: "", figure: gaugeFigure(g, units), fill: g.fill, tone,
                  tag: tone && <Tag tone={tone}>{tone === "crit" ? t.ui.infra.hardware.crit : t.ui.infra.hardware.warn}</Tag>,
                  lines: gaugeLines(g, s, units),
                }}
              />
            );
          })}
        </Tiles>
      </StaleMark>
    </div>
  );
}
