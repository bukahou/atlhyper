/**
 * 外面的机器上的脚本失败了、没按时跑：标题与后面接的几段。用了多久、平时多久一次与通知同一种写法（what.test.ts 按同一份样例核对）
 */
import { durationLabel } from "@/ui/incidents/format";
import { fill } from "@/ui/format/template";
import type { IncidentWhat, SaidWhat, WhatCopy } from "./what";

type ScriptTrouble = NonNullable<IncidentWhat["script"]>;

/** 给人看的名字：定时器的不带 .timer */
export const scriptLabel = (item: string) => item.replace(/\.timer$/, "");

export function sayScript(s: ScriptTrouble, late: boolean, copy: WhatCopy): SaidWhat {
  const c = copy.script;
  const names = { machine: s.machine, script: scriptLabel(s.script) };
  // 与通知一样只写到整分钟
  const long = (seconds: number) => durationLabel(seconds < 60 ? seconds : Math.floor(seconds / 60) * 60, c.duration);
  if (late) {
    const notes = s.everySeconds ? [fill(c.every, { time: long(s.everySeconds) })] : [];
    return { title: fill(c.late, names), notes, clauses: notes };
  }
  const took = s.seconds === undefined ? "" : s.usualSeconds === undefined ? fill(c.took, { time: long(s.seconds) }) : fill(c.tookUsual, { time: long(s.seconds), usual: long(s.usualSeconds) });
  const runs = s.runs ?? 0;
  const often = runs < 2 ? "" : s.failures === 1 ? fill(c.firstTime, { n: runs }) : fill(c.often, { n: runs, k: s.failures ?? 0 });
  const notes = [took, often].filter(Boolean);
  return { title: s.exitCode === undefined ? fill(c.failed, names) : fill(c.failedCode, { ...names, code: s.exitCode }), notes, clauses: notes };
}
