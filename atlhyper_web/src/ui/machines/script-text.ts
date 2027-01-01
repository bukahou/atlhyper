/** 外面的机器上的一个脚本写成几句：现在怎样、平时怎样、为什么不判它没按时跑。都由后端判，这里只填字 */
import type { Machine, MachineScript } from "@/api/machines";
import type { Translations } from "@/types/i18n";
import { fill, fillCount } from "@/lib/format/template";
import { durationLabel } from "@/ui/incidents/format";
import type { Tone } from "@/ui/primitives/basic";

const TONE: Record<MachineScript["state"], Tone> = { failed: "crit", late: "warn", running: "acc", ok: "ok", paused: "", unknown: "", never: "" };

export function scriptState(x: MachineScript, now: Date, t: Translations): { tone: Tone; text: string } {
  const s = t.ui.machines.scripts;
  const tone = TONE[x.state];
  if (x.state === "failed" && x.exitCode !== null) return { tone, text: fill(s.failedCode, { code: x.exitCode }) };
  if (x.state === "late" && x.expectedAt) return { tone, text: fill(s.state.late, { time: durationLabel((now.getTime() - Date.parse(x.expectedAt)) / 1000, t.ui.incidents.duration) }) };
  return { tone, text: s.state[x.state] };
}

/** 平时多久一次、用多久；都说不出来时写看到过几次 */
export function scriptUsual(x: MachineScript, t: Translations): string {
  const s = t.ui.machines.scripts;
  const long = (seconds: number) => durationLabel(seconds, t.ui.incidents.duration);
  // 差几秒的写成整分钟：每小时一次的量出来常是 3599 秒
  const time = x.everySeconds === null ? "" : long(x.everySeconds < 60 ? x.everySeconds : Math.round(x.everySeconds / 60) * 60);
  const usual = x.usualSeconds === null ? "" : long(x.usualSeconds);
  if (time && usual) return fill(s.everyTook, { time, usual });
  if (time) return fill(s.every, { time });
  if (usual) return fill(s.tookOnly, { usual });
  return x.runs > 0 ? fillCount(s.runs, x.runs) : "";
}

/** 列表里的一栏：几个失败、几个没按时跑；都好的写几个都正常，没有的写没有 */
export function scriptsSummary(m: Pick<Machine, "scripts">, t: Translations): { tone: Tone; text: string } | null {
  const s = t.ui.machines.scripts;
  const c = m.scripts;
  if (!c) return null;
  const bad = [c.failed > 0 ? fill(s.failed, { n: c.failed }) : "", c.late > 0 ? fill(s.late, { n: c.late }) : ""].filter(Boolean);
  if (bad.length > 0) return { tone: c.failed > 0 ? "crit" : "warn", text: bad.join(t.ui.join.list) };
  return { tone: "", text: c.own === 0 ? s.none : fillCount(s.allGood, c.own) };
}
