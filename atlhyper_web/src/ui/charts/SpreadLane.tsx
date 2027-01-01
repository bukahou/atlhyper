"use client";

/**
 * 「怎么传开的」的一行图：曲线平时是这个服务自己的颜色（不是服务的灰色），只有坏着的那一段是红的；没有曲线的画一段色带，副本断了的写成掉下去的台阶。
 * 按容器的实际宽度画，字不变形
 */
import { useId } from "react";
import type { IncidentChain } from "@/api/aiops";
import type { SpreadRow } from "@/lib/incident/spread";
import { clockText, seriesCrossesDays } from "@/lib/format/time";
import { useMeasuredWidth } from "./useMeasuredWidth";

const TOP = 18;

interface Props {
  row: SpreadRow;
  times: string[];
  window: IncidentChain["window"];
  marks: { at: string; text: string }[];
  label: string;
  /** 这个服务是第几种颜色（identity.css）；不是服务的不给 */
  hue?: number;
  /** 图多高；总览上那张比事件详情里的一行高 */
  height?: number;
}

export function SpreadLane({ row, times, window, marks, label, hue, height: H = 76 }: Props) {
  const FLOOR = H - 4;
  const [ref, width] = useMeasuredWidth<HTMLDivElement>();
  const clip = useId();
  const from = Date.parse(window.from);
  const to = Date.parse(window.to);
  const x = (iso: string | number) => Math.max(0, Math.min(width, (((typeof iso === "string" ? Date.parse(iso) : iso) - from) / Math.max(1, to - from)) * width));
  // 曲线从平时升上去的那一笔也是红的：往前一格
  const rise = row.shape === "curve" ? window.stepSeconds * 1000 : 0;
  const bad = row.bad.map((b) => {
    const left = x(Date.parse(b.from) - rise);
    return { left, width: Math.max(3, (b.to ? x(b.to) : width) - left) };
  });
  const line = row.shape === "curve" ? curvePath(row.values, times.map((t) => x(t)), FLOOR) : row.replicas && row.replicas.down > 0 ? stepPath(row.replicas, bad[0].left, bad[0].left + bad[0].width, width, FLOOR) : `M0,${FLOOR}H${width}`;
  return (
    <div ref={ref} className={hue === undefined ? "g-lane-fig" : `g-lane-fig hue${hue}`}>
      {width > 0 && (
        <svg width={width} height={H} viewBox={`0 0 ${width} ${H}`} role="img" aria-label={label}>
          <defs>
            <clipPath id={clip}>{bad.map((b) => <rect key={b.left} x={b.left} y={0} width={b.width} height={H} />)}</clipPath>
          </defs>
          {row.shape === "band" && bad.map((b) => <rect key={b.left} className="band" x={b.left} y={TOP} width={b.width} height={FLOOR - TOP} />)}
          <path className="ln" d={line} />
          <g clipPath={`url(#${clip})`}>
            {row.shape === "curve" && <path className="under" d={`${line}L${lastX(line)},${FLOOR}L${firstX(line)},${FLOOR}Z`} />}
            <path className="ln cover" d={line} />
            <path className="ln bad" d={line} />
          </g>
          {placeMarks(marks.map((m) => ({ ...m, x: x(m.at) })), width).map((m) => (
            <g key={m.text} className="mark">
              <line x1={m.x} x2={m.x} y1={12} y2={FLOOR} />
              {m.hidden ? <title>{m.text}</title> : <text x={m.x + (m.left ? -5 : 5)} y={11} textAnchor={m.left ? "end" : "start"}>{m.text}</text>}
            </g>
          ))}
        </svg>
      )}
    </div>
  );
}

/** 一段字大约多宽：汉字、假名一个 12，其余 6.5 */
const textWidth = (text: string) => [...text].reduce((w, ch) => w + (ch > "\u2e7f" ? 12 : 6.5), 8);

/** 时刻的字放线的右边；会压到后面一条线、或靠右放不下的放左边；两边都会压到别的字时只画线（悬停看得到） */
export function placeMarks<T extends { x: number; text: string }>(marks: T[], width: number): (T & { left: boolean; hidden: boolean })[] {
  let taken = 0; // 已经写到哪里
  return marks.map((m, i) => {
    const need = textWidth(m.text);
    const fits = m.x >= taken && m.x + need <= width;
    const left = m.x - need >= taken && !(fits && m.x + need <= (marks[i + 1]?.x ?? width));
    const hidden = !left && !fits;
    if (!hidden) taken = left ? m.x : m.x + need;
    return { ...m, left, hidden };
  });
}

function curvePath(values: readonly (number | null)[], xs: number[], FLOOR: number): string {
  const known = values.filter((v): v is number => v !== null);
  if (known.length === 0) return "";
  const max = Math.max(...known) * 1.08 || 1;
  let d = "";
  let up = false;
  values.forEach((v, i) => {
    if (v === null) return void (up = false);
    d += `${up ? "L" : "M"}${xs[i].toFixed(1)},${(FLOOR - (Math.max(0, v) / max) * (FLOOR - TOP)).toFixed(1)}`;
    up = true;
  });
  return d;
}

/** 还能用几个副本：坏之前满的，坏着时掉下去，好了再上来 */
function stepPath(r: { desired: number; down: number }, left: number, right: number, width: number, FLOOR: number): string {
  const y = (n: number) => FLOOR - (n / Math.max(1, r.desired)) * (FLOOR - TOP - 6);
  return `M0,${y(r.desired)}H${left}V${y(r.desired - r.down)}H${right}${right < width ? `V${y(r.desired)}H${width}` : ""}`;
}

const firstX = (d: string) => /^M([\d.]+)/.exec(d)?.[1] ?? "0";
const lastX = (d: string) => /([\d.]+),[\d.]+$/.exec(d)?.[1] ?? "0";

/** 下面共用的时间轴：头、中、尾三个时刻 */
export function SpreadAxis({ from, to }: { from: string; to: string }) {
  const [a, b] = [Date.parse(from), Date.parse(to)];
  const withDate = seriesCrossesDays([a, b]);
  return (
    <div className="g-axis" aria-hidden="true">
      <span />
      <div>{[a, (a + b) / 2, b].map((t) => <span key={t}>{clockText(t, withDate)}</span>)}</div>
      <span />
    </div>
  );
}
