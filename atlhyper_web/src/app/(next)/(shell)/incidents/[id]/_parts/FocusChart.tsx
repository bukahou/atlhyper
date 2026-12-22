"use client";

/** 侧卡的小图：出问题的那一环的指标，起点之后标红，虚线是告警线（后端给）；取不到曲线时写原因 */
import type { IncidentChain } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { sparkShape } from "@/lib/incident/page";
import { fill } from "@/ui/format/template";
import { clockText, seriesCrossesDays } from "@/ui/format/time";
import { useChainLanes } from "@/ui/incidents/useChainLanes";

const W = 300;
const H = 74;

export function FocusChart({ chain, live }: { chain: IncidentChain; live: boolean }) {
  const { t } = useI18n();
  const side = t.ui.incidentPage.side;
  const c = t.ui.incidents.chain;
  const lanes = useChainLanes();
  const i = chain.lanes.findIndex((l) => l.key === chain.brief.focusLane);
  if (i < 0) return null;
  const lane = chain.lanes[i];
  const { format, name } = lanes(chain)[i];
  const line = chain.brief.line;
  const shape = lane.metric ? sparkShape(lane.values, lane.onsetIndex, line?.value ?? null, W, H) : null;
  if (!shape || !lane.metric) return <p className="mut2 sm">{c.reason[lane.reason] ?? lane.reason}</p>;
  const metric = c.metric[lane.metric.key] ?? lane.metric.key;
  const value = live ? lane.current : lane.peak;
  const times = chain.timestamps.map((x) => Date.parse(x));
  const withDate = seriesCrossesDays(times);
  return (
    <figure className="if-spark">
      <figcaption>
        <span className="mono clip" title={name}>{name}</span>
        <span>{metric}</span>
        {value && <b>{fill(live ? side.now : side.peak, { v: format(value.value) })}</b>}
      </figcaption>
      <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" role="img" aria-label={`${name} ${metric}`}>
        <path className="area" d={shape.area} />
        <path d={shape.line} />
        {shape.onset !== null && (
          <svg className="bad" x={shape.onset} y={0} width={W - shape.onset} height={H} viewBox={`${shape.onset} 0 ${W - shape.onset} ${H}`} preserveAspectRatio="none">
            <rect className="under" x={shape.onset} y={0} width={W} height={H} />
            <path className="area" d={shape.area} />
            <path d={shape.line} />
          </svg>
        )}
        {shape.threshold !== null && <line x1={0} x2={W} y1={shape.threshold} y2={shape.threshold} />}
      </svg>
      <div className="ed-ax">
        <span>{clockText(times[0], withDate)}</span>
        {line && <span>{fill(side.line[line.basis], { v: format(line.value) })}</span>}
        <span>{live ? side.nowAxis : clockText(times[times.length - 1], withDate)}</span>
      </div>
    </figure>
  );
}
