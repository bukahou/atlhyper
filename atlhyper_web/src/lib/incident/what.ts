/**
 * 「出了什么事」写成话（纯函数）：用哪种说法、填什么都由后端给（IncidentWhat），这里只按语言文件填。
 * clauses 是拼出来的每一段，与通知里的字逐段相同（what.test.ts 按同一份样例核对）
 */
import type { components } from "@/types/api.gen";
import type { whatZh } from "@/i18n/locales/ui-what-zh";
import { signalReasonText, type ReasonTexts } from "@/lib/incident/view-format";
import type { IncidentSignal } from "@/types/incident-view";
import { formatBytes } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { sayContainer, sayDisk, sayHardware, sayMiddleware, sayScript } from "./script-text";

export type IncidentWhat = components["schemas"]["IncidentWhat"];
export type WhatCopy = typeof whatZh;

export interface WhatTexts {
  copy: WhatCopy;
  reasons: ReasonTexts;
  /** 信号类型 → 叫法（没有专门说法的问题用） */
  signals: Record<string, string>;
  /** 告警条件的数与单位写成一个数 */
  conditionValue?: (v: number, unit: string) => string;
}

export interface SaidWhat {
  title: string;
  /** 标题放不下的几段：平时多少、主要是哪个接口、断了几个副本…… */
  notes: string[];
  clauses: string[];
}

const TIME_UNITS = new Set(["ms", "p99_ms", "avg_ms"]);

/** 一个数带上单位；一秒以上的耗时写秒，最多两位小数（与后端 UsualUnit.amountIn 同一套位数） */
export function amountText(unit: string, v: number, copy: WhatCopy): string {
  if (TIME_UNITS.has(unit) && v >= 1000) return fill(copy.seconds, { v: Number((v / 1000).toFixed(2)) });
  const digits = v === 0 ? 0 : Math.abs(v) < 1 && (unit === "percent" || unit === "per_second") ? 2 : Math.abs(v) < 10 && !(unit === "per_5m" && Math.abs(v) >= 1) ? 1 : 0;
  return fill(copy.amount[unit] ?? "{v}", { v: Number(v.toFixed(digits)) });
}

/** 占百分之几：不到 1 的写一位小数，其余写整数 */
export const shareText = (percent: number) => String(Number(percent.toFixed(percent < 1 ? 1 : 0)));

export const levelText = (unit: string, v: number, copy: WhatCopy) => fill(copy.level[unit] ?? "{v}", { v: amountText(unit, v, copy) });

function usualText(w: IncidentWhat, copy: WhatCopy): string {
  const n = w.number;
  if (!n || n.usual === null) return "";
  const v = amountText(n.unit, n.usual, copy);
  if (n.times > 0) return fill(copy.usualTimes, { n: n.times, v });
  return w.kind === "no_requests" ? fill(copy.usualPerMinute, { v }) : fill(copy.usual[n.bound], { v });
}

/** 断了几个副本；都在的不写 */
export function downText(r: IncidentWhat["replicas"], copy: WhatCopy): string {
  if (!r || r.down === 0) return "";
  if (r.down >= r.desired) return r.desired === 1 ? copy.down.noneOne : fill(copy.down.none, { n: r.desired });
  return fill(copy.down.some, { n: r.desired, down: r.down });
}

/** 慢的只是一个接口时，那个数前面写明是哪个接口、占请求的百分之几；说的是整个服务时原样 */
function whoseText(w: IncidentWhat, now: string, copy: WhatCopy): string {
  const op = w.operation;
  return w.onlyOperation && op ? fill(copy.onlyOperation, { name: op.name, share: shareText(op.sharePercent), what: now }) : now;
}

function operationText(w: IncidentWhat, copy: WhatCopy): string {
  const op = w.operation;
  if (!op || !w.number) return "";
  if (w.onlyOperation) return copy.wholeServiceFine;
  const amount = (v: number) => amountText(w.number!.unit, v, copy);
  if (op.usual === null && op.seldom) return fill(copy.operationSeldom, { name: op.name, now: amount(op.now), times: op.seldom });
  return op.usual === null ? fill(copy.operationNew, { name: op.name, now: amount(op.now) }) : fill(copy.operation, { name: op.name, now: amount(op.now), usual: amount(op.usual) });
}

function memoryClause(w: IncidentWhat, copy: WhatCopy): string[] {
  const m = w.memory;
  if (!m) return [];
  if (w.kind === "memory_filling") return [fill(copy.memoryFilling, { now: formatBytes(m.nowBytes, 0), limit: formatBytes(m.limitBytes, 0) })];
  if (!m.limit) return [fill(copy.memoryKilledNoLimit, { container: m.container })];
  return m.restarts >= 2 ? [fill(copy.memoryKilled, { limit: m.limit }), copy.memoryKilledMany] : [fill(copy.memoryKilled, { limit: m.limit })];
}

const KINDS: Record<string, string> = { deployment: "Deployment", statefulset: "StatefulSet", daemonset: "DaemonSet", cronjob: "CronJob", job: "Job", pod: "Pod" };
const objectName = (o: { type: string; namespace: string; name: string }) => [KINDS[o.type], [o.namespace, o.name].filter(Boolean).join("/")].filter(Boolean).join(" ");

/** 没起来的新版本是怎么坏的：按信号用哪一种说法 */
const NEW_VERSION_BROKE: Record<string, IncidentWhat["kind"]> = { container_crash: "container", restarts: "restarted", k8s_event: "event" };

/** 没有数的几种：坏成什么样 */
function brokenClauses(w: IncidentWhat, t: WhatTexts): string[] {
  const c = t.copy;
  const reason = signalReasonText((w.signal || "container_crash") as IncidentSignal, w.reason, t.reasons);
  switch (w.kind) {
    case "container": return [fill(c.container, { reason })];
    case "restarted": return [c.restarted];
    case "new_version": return [c.newVersion, brokenClauses({ ...w, kind: NEW_VERSION_BROKE[w.signal] ?? "signal" }, t)[0]];
    case "node": return [c.node[w.reason] ?? reason];
    case "event": return [c.event[w.reason] ?? reason];
    case "no_pods": return [fill(c.noPods, { n: w.replicas?.desired ?? 0 })];
    case "unreachable": return [c.unreachable];
    case "cert_expiring": return [fill(c.cert, { n: w.days })];
    case "machine_silent": return [c.machine.silent];
    case "rollout": return [signalReasonText("rollout_stuck", w.reason, t.reasons)];
    case "no_own_signal": return [c.noOwnSignal];
    case "memory_killed":
    case "memory_filling": return memoryClause(w, c);
    case "condition": {
      const x = w.condition;
      const value = (v: number) => t.conditionValue?.(v, x?.unit ?? "") ?? String(v);
      return x ? [fill(c.condition, { name: x.name, v: value(x.value) })] : [c.conditionHidden];
    }
    case "unavailable": return [];
    default: return [[t.signals[w.signal] ?? "", reason].filter(Boolean).join(" · ")];
  }
}

/** 没有声音的机器：一台说说不出是哪一种、磁盘最后多少；几台一起停的说是哪几台、多半为什么 */
function sayMachines(m: NonNullable<IncidentWhat["machines"]>, who: string, c: WhatCopy): SaidWhat {
  const s = c.machine;
  if (m.count > 1) {
    const listed = m.names.join(c.listSep);
    const names = m.count > m.names.length ? fill(s.more, { names: listed, n: m.count }) : listed;
    const notes = m.all ? [fill(s.togetherAll, { n: m.count }), s.commonCause] : [fill(s.together, { names }), s.sharedCause];
    return { title: m.all ? s.all : fill(s.some, { who, n: m.count }), notes, clauses: notes };
  }
  const notes = [s.why, m.diskPct === undefined ? "" : fill(s.disk, { n: Math.round(m.diskPct) })].filter(Boolean);
  return { title: fill(c.title.machine_silent, { who, clause: s.silent }), notes, clauses: notes };
}

const NUMBER_TITLES = new Set(["failing", "slow", "few_requests", "requests_off", "error_logs"]);

/** 谁出了什么事；live 是还没好。who 由调用方给（主体名，从外面打不开的写域名） */
export function sayWhat(w: IncidentWhat | null | undefined, who: string, live: boolean, t: WhatTexts): SaidWhat {
  const c = t.copy;
  if (!w) return { title: fill(c.title.unknown, { who }), notes: [], clauses: [] };
  if (w.machines) return sayMachines(w.machines, who, c);
  if (w.script) return sayScript(w.script, w.kind === "script_late", c);
  if (w.machineContainer) return sayContainer(w.machineContainer, c);
  if (w.disk) return sayDisk(w.disk, c);
  if (w.hardware) return sayHardware(w.hardware, c);
  if (w.middleware) return sayMiddleware(w.middleware, c);
  const usual = usualText(w, c);
  const down = downText(w.replicas, c);
  const extra = [operationText(w, c), w.services.length > 0 ? fill(c.services, { list: w.services.join(c.listSep) }) : ""];
  const n = w.number;
  if (n && (NUMBER_TITLES.has(w.kind) || w.kind === "no_requests")) {
    const now = w.kind === "no_requests" ? c.noRequests : n.now === null ? (t.signals[w.signal] ?? "") : whoseText(w, levelText(n.unit, n.now, c), c);
    if (w.kind === "failing") {
      const title = live && n.now !== null ? fill(c.title.failingLive, { who, v: amountText(n.unit, n.now, c) }) : fill(c.title.failing, { who, clause: now });
      const notes = [usual, down, ...extra].filter(Boolean);
      return { title, notes, clauses: [now, ...notes] };
    }
    const clause = [now, usual].filter(Boolean).join(c.sep);
    const notes = [down, ...extra].filter(Boolean);
    return { title: fill(c.title[w.kind] ?? c.title.plain, { who, clause }), notes, clauses: [now, usual, ...notes].filter(Boolean) };
  }
  const broken = brokenClauses(w, t).filter(Boolean);
  const behind = w.behind ? fill(c.behind, { name: objectName(w.behind) }) : "";
  const line = w.condition ? fill(c.conditionLine[w.condition.op], { v: t.conditionValue?.(w.condition.threshold, w.condition.unit) ?? w.condition.threshold }) : "";
  // 副本断了几个放进标题：还接不接得了请求是最要紧的；一个 Pod 都没有的已经说过
  const lead = [...broken, w.kind === "no_pods" ? "" : down].filter(Boolean);
  const template = c.title[w.kind] ?? c.title.plain;
  const why = w.kind === "unreachable" && w.reason === "cert_expired" ? c.certExpired : "";
  const notes = [line, why, behind, ...extra].filter(Boolean);
  return { title: lead.length ? fill(template, { who, clause: lead.join(c.sep) }) : fill(c.title.unknown, { who }), notes, clauses: [...lead, ...notes] };
}
