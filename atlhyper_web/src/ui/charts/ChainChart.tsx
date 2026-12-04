"use client";

/**
 * 故障链图：左列是各环的名字，中间共用一条时间轴、一环一条带，右列是各环的结论。
 * 每条带在起点之后改成红色；各环起点按时间连成虚线，起点旁写比源头晚多久。悬停显示那一刻各环的值与 K8s 事件。
 */
import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { clockText, seriesCrossesDays } from "@/ui/format/time";
import { chainGeometry } from "./chain";

export interface ChainChartLane {
  key: string;
  /** 左列（名字处可以放链接，由调用方决定） */
  left: ReactNode;
  right: ReactNode;
  /** 悬停提示里这一环的名字 */
  name: string;
  values: (number | null)[];
  yMax?: number;
  onsetIndex: number | null;
  /** 起点旁的字（比源头晚多久） */
  onsetLabel: string;
  marks: { index: number; label: string }[];
  dim: boolean;
  format: (v: number) => string;
}


export function ChainChart({
  lanes,
  times,
  label,
  rowH = 64,
  compact = false,
  selected = -1,
  onSelect,
}: {
  lanes: ChainChartLane[];
  times: string[];
  label: string;
  rowH?: number;
  /** 总览里用的窄版：左右两列收窄 */
  compact?: boolean;
  /** 选中的那一环（高亮整行）；给了 onSelect 时点一行就选它 */
  selected?: number;
  onSelect?: (k: number) => void;
}) {
  const box = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  const [hover, setHover] = useState<number | null>(null);
  const uid = useId().replace(/:/g, "");
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(([e]) => setWidth(Math.round(e.contentRect.width)));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const n = times.length;
  // 跨天的事件（如持续一天以上）刻度与提示带日期
  const withDate = seriesCrossesDays(times.map((x) => Date.parse(x)));
  const clock = (iso: string) => clockText(Date.parse(iso), withDate);
  const g = chainGeometry(
    lanes.map((l) => ({ values: l.values, yMax: l.yMax, onsetIndex: l.onsetIndex, marks: l.marks.map((m) => m.index) })),
    n,
    width,
    rowH,
  );
  const H = rowH * lanes.length + 24;
  const ticks = [0, Math.floor((n - 1) / 2), n - 1].filter((v, i, a) => v >= 0 && a.indexOf(v) === i);

  return (
    <div className={`chain${compact ? " compact" : ""}`} style={{ "--rh": `${rowH}px`, "--n": lanes.length } as React.CSSProperties}>
      {lanes.map((l, k) => (
        <div key={l.key} className={`cl${k === selected ? " on" : ""}`} style={{ gridRow: k + 1, cursor: onSelect ? "pointer" : "default" }} onClick={onSelect ? () => onSelect(k) : undefined}>
          {l.left}
        </div>
      ))}
      <div className={`cplot chart${hover !== null ? " hov" : ""}`} ref={box} style={{ gridRow: `1 / span ${lanes.length + 1}`, position: "relative" }}>
        {g && (
          <svg
            width={width}
            height={H}
            role="img"
            aria-label={label}
            onMouseMove={(e) => setHover(g.indexAt(e.nativeEvent.offsetX))}
            onMouseLeave={() => setHover(null)}
            onClick={onSelect ? (e) => {
              const k = Math.floor(e.nativeEvent.offsetY / rowH);
              if (k >= 0 && k < lanes.length) onSelect(k);
            } : undefined}
          >
            <defs>
              <linearGradient id={`${uid}s`} x1="0" y1="0" x2="0" y2="1">
                <stop offset="0" style={{ stopColor: "var(--series)", stopOpacity: 0.22 }} />
                <stop offset="1" style={{ stopColor: "var(--series)", stopOpacity: 0 }} />
              </linearGradient>
              <linearGradient id={`${uid}c`} x1="0" y1="0" x2="0" y2="1">
                <stop offset="0" style={{ stopColor: "var(--crit)", stopOpacity: 0.32 }} />
                <stop offset="1" style={{ stopColor: "var(--crit)", stopOpacity: 0 }} />
              </linearGradient>
              {g.lanes.map((lg, k) =>
                lg.onset ? (
                  <g key={k}>
                    <clipPath id={`${uid}L${k}`}>
                      <rect x={0} y={lg.top} width={lg.onset.x} height={rowH} />
                    </clipPath>
                    <clipPath id={`${uid}R${k}`}>
                      <rect x={lg.onset.x} y={lg.top} width={width} height={rowH} />
                    </clipPath>
                  </g>
                ) : null,
              )}
            </defs>
            {g.lanes.map((lg, k) => (
              <g key={lanes[k].key}>
                <rect className={`cband${k === selected ? " on" : ""}`} x={0} y={lg.top} width={width} height={rowH} />
                {k > 0 && <line className="gl" x1={0} x2={width} y1={lg.top} y2={lg.top} />}
                {lg.onset ? (
                  <>
                    <path d={lg.area} fill={`url(#${uid}s)`} clipPath={`url(#${uid}L${k})`} />
                    <path d={lg.area} fill={`url(#${uid}c)`} clipPath={`url(#${uid}R${k})`} />
                    <path className="ln" d={lg.line} clipPath={`url(#${uid}L${k})`} />
                    <path className="ln c" d={lg.line} clipPath={`url(#${uid}R${k})`} />
                  </>
                ) : (
                  <>
                    <path d={lg.area} fill={`url(#${uid}s)`} />
                    <path className={`ln${lanes[k].dim ? " dim" : ""}`} d={lg.line} />
                  </>
                )}
                {lg.marks.map((x, i) => (
                  <path key={i} className="mk" d={`M${x - 4},${lg.top + 4}h8l-4,6.5z`} />
                ))}
              </g>
            ))}
            {g.propagation && <path className="prop flow" d={g.propagation} />}
            {g.lanes.map((lg, k) =>
              lg.onset ? (
                <g key={k}>
                  <circle className="pd" cx={lg.onset.x} cy={lg.onset.y} r={5} />
                  {lanes[k].onsetLabel && (
                    <text className="pdl" x={lg.onset.x - 9} y={lg.onset.y - 7} textAnchor="end">
                      {lanes[k].onsetLabel}
                    </text>
                  )}
                </g>
              ) : null,
            )}
            {ticks.map((i) => (
              <text key={i} className="xl" x={g.x(i)} y={H - 6} textAnchor={i === 0 ? "start" : i === n - 1 ? "end" : "middle"}>
                {clock(times[i])}
              </text>
            ))}
            {hover !== null && <line className="ch" x1={g.x(hover)} x2={g.x(hover)} y1={0} y2={g.plotHeight} />}
            <rect className="hit" x={0} y={0} width={width} height={g.plotHeight} />
          </svg>
        )}
        {g && hover !== null && (
          <div className="tt" style={{ left: Math.max(0, Math.min(g.x(hover) + 14, width - 220)), top: 0 }}>
            <b>{clock(times[hover])}</b>
            {lanes.map((l) => {
              const v = l.values[hover];
              const mark = l.marks.find((m) => m.index === hover);
              return (
                <span key={l.key}>
                  {l.name}
                  <em>
                    {v === null || v === undefined ? "—" : l.format(v)}
                    {mark && ` · ${mark.label}`}
                  </em>
                </span>
              );
            })}
          </div>
        )}
      </div>
      {lanes.map((l, k) => (
        <div key={l.key} className={`cv${k === selected ? " on" : ""}`} style={{ gridRow: k + 1, cursor: onSelect ? "pointer" : "default" }} onClick={onSelect ? () => onSelect(k) : undefined}>
          {l.right}
        </div>
      ))}
    </div>
  );
}
