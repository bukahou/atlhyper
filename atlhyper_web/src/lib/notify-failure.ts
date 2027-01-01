/**
 * 通知设置页写操作失败的归类（纯函数）
 */
import { isAxiosError } from "axios";
import { fill } from "@/lib/format/template";

/** 后端判出的哪一项不合格：代码与字段名 → 话（通知设置与维护时段共用），以及「还有谁在用」怎么写 */
export interface NotifyProblemCopy {
  /** 原因代码 → 模板：{field} 与后端给的参数 */
  problems: Record<string, string>;
  /** 请求里的字段名 → 表单上的叫法；没列到的照字段名 */
  fields: Record<string, string>;
  useRule: string; // {name}
  useDefault: string;
  useSep: string;
}

export type NotifyFailureCopy = Record<NotifyWriteFailure, string> & NotifyProblemCopy;

/** 写操作失败的原因，页面据此选提示语 */
export type NotifyWriteFailure = "conflict" | "notFound" | "invalidInput" | "sendFailed" | "unknown";

/**
 * 把写操作抛出的错误归成几类原因。
 *
 * 按状态码而不是后端的错误文案判断：文案是句子，随时可能改写，状态码是接口约定。
 * 409 = 名称重复或仍被引用；502 = 测试消息发不出去。
 */
export function notifyWriteFailure(error: unknown): NotifyWriteFailure {
  if (!isAxiosError(error)) return "unknown";
  switch (error.response?.status) {
    case 409:
      return "conflict";
    case 404:
      return "notFound";
    case 400:
      return "invalidInput";
    case 502:
      return "sendFailed";
    default:
      return "unknown";
  }
}

/**
 * 后端给的具体原因写成话：响应里的 problem 代码 + field + params。
 * 没有代码、或代码不认识时为空串（只写归类的那一句，⛔ 不把后端的原文直接给人看：原文只有一种语言）。
 */
export function notifyFailureReason(error: unknown, copy: NotifyProblemCopy): string {
  if (!isAxiosError(error)) return "";
  const body = error.response?.data as { field?: unknown; problem?: unknown; params?: Record<string, unknown> } | undefined;
  if (typeof body?.problem !== "string") return "";
  const template = copy.problems[body.problem];
  if (!template) return "";
  const field = typeof body.field === "string" ? (copy.fields[body.field] ?? body.field) : "";
  const params = body.params ?? {};
  const rules = Array.isArray(params.rules) ? params.rules.map((name) => fill(copy.useRule, { name: String(name) })) : [];
  const uses = [...rules, ...(params.defaultPolicy === true ? [copy.useDefault] : [])].join(copy.useSep);
  const texts = Object.fromEntries(Object.entries(params).map(([k, v]) => [k, typeof v === "number" ? v : String(v)]));
  return fill(template, { ...texts, field, uses });
}

/** 写操作失败时显示给用户的一句话：按失败原因选提示语；知道具体是哪一项、为什么时附在后面 */
export function notifyFailureText(error: unknown, copy: NotifyFailureCopy, paren: string): string {
  const failure = notifyWriteFailure(error);
  const reason = notifyFailureReason(error, copy);
  return reason === "" ? copy[failure] : copy[failure] + fill(paren, { text: reason });
}
