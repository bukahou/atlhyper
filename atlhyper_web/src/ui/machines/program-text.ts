/** 一台机器上的程序写成两句：是哪一版；现在怎样（正在换的写到哪一步了，没有换成的写没有换成，别的写与主控带着的比怎样）。都由后端判 */
import type { Machine } from "@/api/machines";
import type { Translations } from "@/types/i18n";
import { fill } from "@/lib/format/template";
import { ago } from "@/lib/format/time";

export type ProgramTone = "" | "warn" | "busy";

type Update = NonNullable<Machine["program"]["update"]>;

/** 没有换成、上面也还不是那一版的：要说出来。后来到机器上跑过命令、换好了的为 null */
export const failedStill = ({ update, version, state }: Machine["program"]): Update | null =>
  update?.phase === "failed" && version !== update.version && state !== "current" ? update : null;

/** 要说的那一次：在排、在换的，与没有换成的 */
const telling = (p: Machine["program"]): Update | null => (p.update && p.update.phase !== "done" && p.update.phase !== "failed" ? p.update : failedStill(p));

export function programText({ program: p }: Machine, carried: string, now: Date, t: Translations): { version: string; line: string; tone: ProgramTone } {
  const s = t.ui.machines.program;
  const version = p.version || (p.state === "unknown" ? t.ui.machines.noReading : s.official);
  const u = telling(p);
  if (u) {
    return { version, line: fill(s.phase[u.phase], { version: u.version, from: u.from }), tone: u.phase === "failed" ? "warn" : "busy" };
  }
  if (p.state === "current" && p.update?.phase === "done") return { version, line: fill(s.phase.done, { version: p.update.version, ago: ago(p.update.phaseAt, now, t.ui.time.ago) }), tone: "" };
  if (p.state === "unknown" && p.version === "") return { version, line: "", tone: "" };
  return { version, line: fill(s.state[p.state], { version: carried }), tone: "" };
}
