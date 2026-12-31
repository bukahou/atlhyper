/** 主控存着的机器历史 → 画哪几张、每张哪几条线（纯函数）。没有存的（内存压力、CPU 拆开的几层）不出现，⛔ 不写成没有数据 */
import type { StoredHistory, StoredPoint } from "@/types/node-metrics";
import type { HistoryLine } from "@/ui/charts/HistoryChart";
import { storedCells } from "@/ui/charts/history";

export type StoredKind = "cpu" | "memory" | "network" | "diskIO" | "temp" | "load" | "mount";

export interface StoredChart {
  id: string;
  kind: StoredKind;
  /** 哪块盘、哪个分区；别的为空串 */
  name: string;
  lines: HistoryLine[];
  /** 分区一共多大 */
  totalBytes?: number;
}

export function storedCharts(history: StoredHistory): StoredChart[] {
  const { data } = history;
  const lines = (points: Record<string, StoredPoint[] | undefined>): HistoryLine[] => Object.entries(points).map(([key, p]) => ({ key, cells: storedCells(p) }));
  const of = (kind: StoredKind, keys: string[] = [kind]): StoredChart => ({ id: kind, kind, name: "", lines: lines(Object.fromEntries(keys.map((k) => [k, data[k]]))) });
  const charts: StoredChart[] = [
    of("cpu"),
    of("memory"),
    of("network", ["netRx", "netTx"]),
    ...history.disks.map((d): StoredChart => ({ id: `disk:${d.device}`, kind: "diskIO", name: d.device, lines: lines({ diskRead: d.read, diskWrite: d.write }) })),
    of("temp"),
    of("load"),
    ...history.mounts.map((m): StoredChart => ({ id: `mount:${m.mount}`, kind: "mount", name: m.mount, lines: lines({ disk: m.used }), totalBytes: m.totalBytes })),
  ];
  return charts.filter((c) => c.lines.some((l) => l.cells.length > 0));
}
