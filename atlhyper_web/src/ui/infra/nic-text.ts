/**
 * 网卡最近断过没有 → 一句话 / 节点表的一格（纯函数）。状态、次数、时刻、从什么时候起有数都是后端给的，这里只填模板。
 */
import type { infraZh } from "@/i18n/locales/ui-infra-zh";
import type { NodeMetricsView } from "@/types/node-metrics";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";

export type NodeNic = NodeMetricsView["nic"];
export type Nic = NodeNic["nics"][number];
type Text = typeof infraZh.nic;

/** 要标出来的两种：断过、断着 */
const warns = (state: NodeNic["state"]) => state === "dropped" || state === "down";

/** 节点表的一格；旧版主控不给这个字段时按不知道 */
export function nicTag(nic: Pick<NodeNic, "state" | "drops"> | undefined, s: Text): { text: string; warn: boolean } {
  if (!nic) return { text: s.tags.unknown, warn: false };
  return { text: fill(s.tags[nic.state], { n: nic.drops }), warn: warns(nic.state) };
}

/** 「最近 24 小时断过 2 次，最近一次 12-20 09:51」；数据盖不住整段时写从什么时候起，不说最近多少小时 */
export function nicLine(nic: Nic, windowHours: number, s: Text, now: Date): string {
  const span = nic.countedFrom ? fill(s.since, { at: shortDateTime(nic.countedFrom, now) }) : fill(s.window, { hours: windowHours });
  const last = shortDateTime(nic.lastDropAt, now);
  const at = nic.lastDropBefore ? fill(s.between, { from: last, to: shortDateTime(nic.lastDropBefore, now) }) : last;
  const text = fill(s.lines[nic.state], { span, n: nic.drops, at });
  return nic.countedFrom && nic.state !== "unknown" ? text + s.partial : text;
}
