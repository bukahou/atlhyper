/** 外面的机器上的 Docker 容器写成几句；停没停、算不算出了事都由后端判，这里只填字 */
import type { Machine, MachineContainer } from "@/api/machines";
import type { Translations } from "@/types/i18n";
import { fill, fillCount } from "@/lib/format/template";
import { durationLabel } from "@/ui/incidents/format";
import type { Tone } from "@/ui/primitives/basic";

export function containerState(x: MachineContainer, now: Date, t: Translations): { tone: Tone; text: string } {
  const s = t.ui.machines.containers.state;
  const long = (seconds: number) => durationLabel(Math.max(seconds, 0), t.ui.incidents.duration);
  if (x.state === "running") return { tone: "ok", text: fill(s.running, { time: long(x.uptimeSeconds ?? 0) }) };
  if (x.state === "stopped") return { tone: x.alerting ? "warn" : "", text: fill(s.stopped, { time: long(x.stoppedAt ? (now.getTime() - Date.parse(x.stoppedAt)) / 1000 : 0) }) };
  return { tone: "", text: s.unknown };
}

/** 列表里的一栏：算出了事的几个；没有的写几个在跑；看不到 Docker 的写为什么 */
export function containersSummary(m: Pick<Machine, "docker" | "containers"> & { state: string }, t: Translations): { tone: Tone; text: string } | null {
  const s = t.ui.machines.containers;
  if (m.state !== "ok") return null;
  const c = m.containers;
  if (m.docker !== "ok" || !c) return m.docker === "waiting" ? null : { tone: m.docker === "gone" ? "warn" : "", text: s.short[m.docker] };
  if (c.alerting > 0) return { tone: "warn", text: fillCount(s.stopped, c.alerting) };
  return { tone: "", text: c.running === 0 ? s.short.ok : fillCount(s.running, c.running) };
}

/** 表旁边的一句：几个在跑、几个停了 */
export function containersAside(m: Machine, t: Translations): string {
  const s = t.ui.machines.containers;
  const c = m.containers;
  return c ? [fillCount(s.running, c.running), c.stopped > 0 ? fillCount(s.stopped, c.stopped) : ""].filter(Boolean).join(" · ") : "";
}
