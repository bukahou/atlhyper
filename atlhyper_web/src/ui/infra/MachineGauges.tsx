"use client";

/**
 * 详情最上面那一排仪表：K8s 节点与外面的机器同一套。有哪几样、多少、与平时比由后端给（gauges），小曲线取自这一页的历史。
 * 取不到的不占一格，在下面收成一行小字。
 */
import { useI18n } from "@/i18n/context";
import type { TimePoint } from "@/ui/charts/timechart";
import type { Tone } from "@/types/tone";
import { Tag } from "@/ui/primitives/basic";
import { useNoTelemetry } from "@/ui/states/NoTelemetry";
import { StaleMark } from "@/ui/states/Stale";
import { absentLines, gaugeFigure, gaugeLines, gaugeSize, type GaugeKey, type NodeGauge, type NodeGauges } from "./gauge-text";
import { Gauge, type GaugeView } from "./Gauge";
import { nicTag, type NodeNic } from "./nic-text";
import { Tiles } from "./Tile";

/** 弧形的两样：里面带小曲线，占宽一些 */
const ARCS: GaugeKey[] = ["cpu", "memory"];
const isArc = (key: GaugeKey) => ARCS.includes(key);

export function MachineGauges({ gauges, points, nic }: { gauges: NodeGauges; points: (key: string) => TimePoint[]; nic?: NodeNic }) {
  const { t } = useI18n();
  const s = t.ui.infra.node.gauges;
  // 没有装遥测的集群本来就只有 CPU 与内存，下面图那里说了，不再一样样列
  const absent = useNoTelemetry() ? [] : absentLines(gauges.absent, s, t.ui.join.list);
  const view = (g: NodeGauge): GaugeView => {
    const tone: Tone = g.tone === "warn" || g.tone === "crit" ? g.tone : "";
    const dropped = g.key === "network" ? nicTag(nic, t.ui.infra.nic) : null;
    return {
      metric: g.key,
      title: s.names[g.key],
      size: gaugeSize(g, s),
      figure: gaugeFigure(g),
      fill: g.fill,
      tone,
      tag: tone && <Tag tone={tone}>{tone === "crit" ? t.ui.infra.hardware.crit : t.ui.infra.hardware.warn}</Tag>,
      lines: [...(dropped?.warn ? [dropped.text] : []), ...gaugeLines(g, s)],
      spark: isArc(g.key) ? points(g.key) : undefined,
    };
  };
  return (
    <div className="c12 mg">
      <StaleMark signal="metrics">
        {gauges.items.length > 0 && (
          <Tiles className="gauges" cols={gauges.items.map((g) => (isArc(g.key) ? "3fr" : "2fr")).join(" ")}>
            {gauges.items.map((g) => <Gauge key={g.key} g={view(g)} />)}
          </Tiles>
        )}
      </StaleMark>
      {absent.length > 0 && <p className="mg-no">{absent.join(t.ui.join.sentence)}</p>}
    </div>
  );
}
