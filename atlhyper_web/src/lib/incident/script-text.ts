/**
 * 一台机器上的脚本失败了、没按时跑，容器停了，盘快满了：标题与后面接的几段。用了多久、平时多久一次与通知同一种写法（what.test.ts 按同一份样例核对）
 */
import { formatBytes } from "@/lib/format/number";
import { durationLabel } from "@/lib/incident/format";
import { fill } from "@/lib/format/template";
import type { IncidentWhat, SaidWhat, WhatCopy } from "./what";

type ScriptTrouble = NonNullable<IncidentWhat["script"]>;
type ContainerTrouble = NonNullable<IncidentWhat["machineContainer"]>;

type DiskTrouble = NonNullable<IncidentWhat["disk"]>;

/** 给人看的名字：定时器的不带 .timer */
export const scriptLabel = (item: string) => item.replace(/\.timer$/, "");

/** 与通知一样只写到整分钟 */
const wholeMinutes = (seconds: number, copy: WhatCopy) => durationLabel(seconds < 60 ? seconds : Math.floor(seconds / 60) * 60, copy.script.duration);

export function sayContainer(x: ContainerTrouble, copy: WhatCopy): SaidWhat {
  const c = copy.machineContainer;
  const notes = x.ranSeconds ? [fill(c.ran, { time: wholeMinutes(x.ranSeconds, copy) })] : [];
  return { title: fill(c.stopped, { machine: x.machine, container: x.container }), notes, clauses: notes };
}

export function sayDisk(d: DiskTrouble, copy: WhatCopy): SaidWhat {
  const c = copy.disk;
  const left = d.totalBytes > 0 ? fill(c.left, { left: formatBytes(d.leftBytes, 1), pct: Math.round(d.leftPct * 10) / 10 }) : ""; // 主控重启之后只记得是哪一块
  const notes = [left, d.days === undefined ? "" : fill(c.days, { n: Math.max(1, Math.round(d.days)) })].filter(Boolean);
  return { title: fill(c.filling, { host: d.host, mount: d.mount }), notes, clauses: notes };
}

type HardwareTrouble = NonNullable<IncidentWhat["hardware"]>;
type HardwareCopy = WhatCopy["hardware"];

/** 最要紧的那一样之外，最多再说几样；与通知相同 */
const hardwareMore = 2;

/** 哪一样东西：盘 sda、软 RAID md0、内存 */
export function hardwareItem(part: string, name: string | undefined, c: HardwareCopy): string {
  return fill(c.items[part] ?? "", { name: name ?? "" }).trim();
}

/** 哪一台、哪一样东西、怎样了；不记得是哪一样时只写哪一台 */
export function hardwareTitle(host: string, part: string, name: string | undefined, code: string, c: HardwareCopy): string {
  if (!c.items[part] || !c.problems[code]) return fill(c.unknown, { host });
  return fill(c.titled, { host, item: hardwareItem(part, name, c), problem: c.problems[code] });
}

/** 一台机器的盘或内存要坏了：标题写最要紧的那一样，后面写型号、多少、该做什么，另外还有哪几样 */
export function sayHardware(h: HardwareTrouble, copy: WhatCopy): SaidWhat {
  const c = copy.hardware;
  const [first, ...rest] = h.findings;
  const whole = (v?: number) => (v === undefined ? "?" : v.toFixed(0));
  const notes = first
    ? [
        first.model ? fill(c.model, { model: first.model }) : "",
        fill(c.notes[first.code] ?? "", { n: whole(first.value), from: whole(first.from) }),
        c.todo[first.code] ?? "",
        ...rest.slice(0, hardwareMore).map((f) => fill(c.also, { item: hardwareItem(f.part, f.name, c), problem: c.problems[f.code] ?? "" })),
        rest.length > hardwareMore ? fill(c.more, { n: rest.length - hardwareMore }) : "",
      ].filter(Boolean)
    : [];
  return { title: hardwareTitle(h.host, first?.part ?? "", first?.name, first?.code ?? "", c), notes, clauses: notes };
}

type MiddlewareTrouble = NonNullable<IncidentWhat["middleware"]>;

/** 最要紧的那一样之外，最多再说几样；与通知相同 */
const middlewareMore = 2;

/** 一样不对写成一句：哪个实例、多少。页面那边没有数的是 null，事件里的是不给 */
export function middlewareNote(f: { code: string; pod?: string; value?: number | null; limit?: number | null; pct?: number | null; seconds?: number | null }, c: WhatCopy["middleware"]): string {
  const amount = (v?: number | null) => (v == null ? "?" : f.code === "memory_full" || f.code === "lagging" ? formatBytes(v, 1) : String(Math.round(v)));
  const line = f.code === "lagging" && f.seconds != null && (f.value == null || f.seconds >= 30) ? c.silent : (c.notes[f.code] ?? "");
  return fill(line, { pod: f.pod ?? "", n: amount(f.value), limit: amount(f.limit), pct: f.pct == null ? "?" : Math.round(f.pct * 10) / 10, seconds: f.seconds ?? "" });
}

/** 一套数据库、缓存：标题写哪一套、最要紧的那一样，后面写多少，另外还有哪几样 */
export function sayMiddleware(m: MiddlewareTrouble, copy: WhatCopy): SaidWhat {
  const c = copy.middleware;
  const notes = m.findings.slice(0, middlewareMore + 1).map((f, i) => {
    const note = middlewareNote(f, c);
    const text = (f.instances ?? 0) > 1 ? note + fill(c.several, { n: f.instances ?? 0 }) : note;
    return i === 0 ? text : fill(c.also, { problem: c.problems[f.code] ?? "", note: text });
  });
  return { title: fill(c.titled, { system: m.label, problem: c.problems[m.findings[0]?.code ?? ""] ?? c.unknown }), notes, clauses: notes };
}

export function sayScript(s: ScriptTrouble, late: boolean, copy: WhatCopy): SaidWhat {
  const c = copy.script;
  const names = { machine: s.machine, script: scriptLabel(s.script) };
  const long = (seconds: number) => wholeMinutes(seconds, copy);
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
