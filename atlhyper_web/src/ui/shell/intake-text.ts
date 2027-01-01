/**
 * 「数据有多新」弹层里的几句：最近一天有没有丢过数据、写库跟不跟得上。判断、条数、时刻都由后端给，这里只填模板。
 */
import type { TelemetryIntake } from "@/types/observe";
import type { popsZh } from "@/i18n/locales/ui-pops-zh";
import { fill } from "@/lib/format/template";
import { grouped } from "@/lib/format/number";
import { shortDateTime } from "@/lib/format/time";

type Texts = Pick<typeof popsZh, "signals" | "intakeLost" | "intakeLostItem" | "intakeRefused" | "intakeFilling" | "silentServiceSep">;

/** 没收下的不写条数：发送方重发一次就再数一次，说不准真的少了多少 */
export function intakeLines(intake: TelemetryIntake | null, now: Date, texts: Texts): string[] {
  if (!intake) return [];
  const lines: string[] = [];
  const latest = (list: TelemetryIntake["lost"]) => list.map((x) => x.lastAt).reduce((a, b) => (Date.parse(a) > Date.parse(b) ? a : b));
  const earliest = (list: TelemetryIntake["lost"]) => list.map((x) => x.firstAt).reduce((a, b) => (Date.parse(a) < Date.parse(b) ? a : b));
  if (intake.queueFilling && intake.queuePct !== null) lines.push(fill(texts.intakeFilling, { pct: intake.queuePct }));
  if (intake.lost.length > 0) {
    const list = intake.lost.map((x) => fill(texts.intakeLostItem, { signal: texts.signals[x.signal], n: grouped(x.items) })).join(texts.silentServiceSep);
    lines.push(fill(texts.intakeLost, { list, time: shortDateTime(latest(intake.lost), now) }));
  }
  if (intake.refused.length > 0) {
    const signals = intake.refused.map((x) => texts.signals[x.signal]).join(texts.silentServiceSep);
    lines.push(fill(texts.intakeRefused, { signals, from: shortDateTime(earliest(intake.refused), now), to: shortDateTime(latest(intake.refused), now) }));
  }
  return lines;
}
