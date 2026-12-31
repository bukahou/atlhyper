/** 一套的曲线 → 每张图画哪几条（纯函数）：一样一张，几种角色各有的（TiDB 的内存）一种角色一张；一条是一个实例，先后照后端给的（主在前） */
import type { MiddlewareHistory } from "@/api/middleware";
import { toPoints } from "@/ui/infra/chart-series";
import type { AreaLayer } from "@/ui/charts/AreaChart";

type Curve = MiddlewareHistory["curves"][number];

export interface CurveChart {
  key: string;
  /** 几种角色都有这一样时写明是哪一种；只有一种的为空串 */
  role: string;
  curves: { pod: string; layer: AreaLayer }[];
}

/** 页面上的先后 */
const ORDER = ["storage", "memory", "connections", "commands", "queries", "commits", "hitPct", "avgMs", "failedPct", "size", "buffer", "evicted"];
/** 一直是 0 就不占一张图的：没有失败、没有淘汰 */
const QUIET = ["failedPct", "evicted"];
const rank = (key: string) => (ORDER.includes(key) ? ORDER.indexOf(key) : ORDER.length);

/** 颜色一共七种，实例更多时从头再用 */
const COLORS = 7;

export function curveCharts(curves: Curve[]): { charts: CurveChart[]; quiet: string[] } {
  const drawn = curves.filter((c) => c.points.length > 1);
  const groups = new Map<string, { key: string; role: string; list: Curve[] }>();
  for (const c of drawn) {
    const id = `${c.key}/${c.role}`;
    const group = groups.get(id) ?? { key: c.key, role: c.role, list: [] };
    group.list.push(c);
    groups.set(id, group);
  }
  const all = [...groups.values()].sort((a, b) => rank(a.key) - rank(b.key));
  const still = (g: { key: string; list: Curve[] }) => QUIET.includes(g.key) && g.list.every((c) => c.points.every((p) => p.value === 0));
  return {
    charts: all.filter((g) => !still(g)).map((g) => ({
      key: g.key,
      role: all.filter((x) => x.key === g.key).length > 1 ? g.role : "",
      curves: g.list.map((c, i) => ({ pod: c.pod, layer: { key: `pod${i % COLORS}`, points: toPoints(c.points) } })),
    })),
    quiet: all.filter(still).map((g) => g.key),
  };
}
