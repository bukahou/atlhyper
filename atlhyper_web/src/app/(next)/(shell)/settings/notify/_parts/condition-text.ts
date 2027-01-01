/**
 * 告警条件的展示写法（纯函数，只做文案映射与数字格式；判断都在后端）
 */
import type { AlertCondition, ConditionTarget, ConditionUnit } from "@/api/conditions";
import { fill } from "@/lib/format/template";

export interface ConditionCopy {
  target: { service: string; serviceEnv: string; envUnlabeled: string; podAll: string; podWorkload: string; nodeAll: string; node: string; host: string; errorGroup: string; pvcAll: string; pvc: string };
  metrics: Record<string, string>;
  units: Record<ConditionUnit, string>;
  ops: { gt: string; lt: string };
  what: string;
  forText: string;
}

const DIGITS: Record<ConditionUnit, number> = { percent: 1, ms: 0, rps: 2, celsius: 1, count: 0, days: 0 };

export function valueText(value: number, unit: ConditionUnit, copy: Pick<ConditionCopy, "units">): string {
  return `${value.toFixed(DIGITS[unit])}${copy.units[unit]}`;
}

export function targetText(t: ConditionTarget, copy: Pick<ConditionCopy, "target">): string {
  switch (t.kind) {
    case "service":
      // 带环境的条件写出盯的是哪个环境（空串 = 未标环境）；不带的（各环境都算）照旧
      return t.env === undefined || t.env === null
        ? fill(copy.target.service, { ns: t.namespace, name: t.name })
        : fill(copy.target.serviceEnv, { ns: t.namespace, name: t.name, env: t.env || copy.target.envUnlabeled });
    case "pod":
      return t.name ? fill(copy.target.podWorkload, { ns: t.namespace, name: t.name }) : fill(copy.target.podAll, { ns: t.namespace });
    case "node":
      return t.name ? fill(copy.target.node, { name: t.name }) : copy.target.nodeAll;
    case "host":
      return fill(copy.target.host, { name: t.name });
    case "error_group":
      return fill(copy.target.errorGroup, { name: t.name });
    case "pvc":
      return t.name ? fill(copy.target.pvc, { ns: t.namespace, name: t.name }) : fill(copy.target.pvcAll, { ns: t.namespace });
  }
}

/** 「错误率高于 5.0%，并持续 5 分钟」；duration 把秒数写成「5 分钟」（由调用方按语言给） */
export function whatText(c: Pick<AlertCondition, "metric" | "op" | "threshold" | "forSeconds">, copy: ConditionCopy, duration: (seconds: number) => string): string {
  const head = fill(copy.what, { metric: copy.metrics[c.metric] ?? c.metric, op: copy.ops[c.op], value: valueText(c.threshold.value, c.threshold.unit, copy) });
  return c.forSeconds > 0 ? head + fill(copy.forText, { d: duration(c.forSeconds) }) : head;
}
