/** 一台不在 K8s 里的机器现在怎样，写成一句；状态由后端判 */
import type { Machine } from "@/api/machines";
import type { Translations } from "@/types/i18n";
import { fill } from "@/lib/format/template";
import { ago, spanText } from "@/lib/format/time";
import type { Tone } from "@/ui/primitives/basic";

export interface MachineStateText {
  tone: Tone;
  text: string;
}

/** 看状态要的几样：机器的详情与节点页那张表的一行都有 */
type Seen = Pick<Machine, "silentSince" | "lastSeenAt" | "status"> & { state: string };

const secondsSince = (iso: string, now: Date) => (now.getTime() - Date.parse(iso)) / 1000;

export function silentSpan(m: Pick<Machine, "silentSince">, now: Date, t: Translations): string {
  return m.silentSince ? spanText(secondsSince(m.silentSince, now), t.ui.time.span) : "";
}

export function machineState(m: Seen, now: Date, t: Translations): MachineStateText {
  const s = t.ui.machines.state;
  switch (m.state) {
    case "silent":
      return { tone: "crit", text: fill(s.silent, { span: silentSpan(m, now, t) }) };
    case "off":
      return { tone: "", text: s.off };
    case "waiting":
      return { tone: "", text: s.waiting };
    case "unknown":
      return { tone: "", text: s.unknown };
  }
  const at = ago(m.lastSeenAt, now, t.ui.time.ago);
  if (m.status.code === "ok") return { tone: "ok", text: fill(s.ok, { ago: at }) };
  const tone: Tone = m.status.tone === "warn" || m.status.tone === "crit" ? m.status.tone : "";
  return { tone, text: fill(s.look, { label: t.ui.infra.nodes.status[m.status.code] ?? m.status.code, ago: at }) };
}
