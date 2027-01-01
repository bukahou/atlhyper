/**
 * 错误页与错误详情共用的展示映射：状态的颜色、分桶的刻度时刻、带进提问页的那句。只做展示，不做判断。
 */
import type { ErrorGroupClass, ErrorGroupState } from "@/api/errors";
import type { Tone } from "@/ui/primitives/basic";
import { fill } from "@/lib/format/template";

/** 新出现、又出现标红，变多标黄，其余不上色 */
export const ERROR_STATE_TONE: Record<ErrorGroupState, Tone> = { new: "crit", back: "crit", rising: "warn", ongoing: "", known: "" };

export const ERROR_STATES: ErrorGroupState[] = ["new", "back", "rising", "ongoing", "known"];

/** 两类：服务端的 / 调用方的问题（筛选标签的顺序） */
export const ERROR_CLASSES: ErrorGroupClass[] = ["server", "client"];

/** 状态的颜色：调用方的问题（4xx、被退回）新出现、变多也不上色（不算出事，后端的结论同一个判法） */
export function errorStateTone(state: ErrorGroupState, cls: ErrorGroupClass): Tone {
  return cls === "client" ? "" : ERROR_STATE_TONE[state];
}

/** 第 i 个桶的起点（后端给起点与桶宽，这里只为刻度写出时刻） */
export function bucketTimes(from: string, stepSeconds: number, n: number): string[] {
  const start = Date.parse(from);
  return Array.from({ length: n }, (_, i) => new Date(start + i * stepSeconds * 1000).toISOString());
}

/** 一种错误里用来起名的几项（后端给） */
export interface ErrorNameParts {
  type: string;
  operation: string;
  /** 被调的路径对没有 traces.read 的人隐去了（后端给的标记） */
  operationHidden: boolean;
  method: string;
  call: boolean;
  peer: string;
  statusCode: number;
}

/** 起名用的几句文案 */
export interface ErrorNameWords {
  /** 调用别人出的错：「调用 {peer}：{operation}」 */
  call: string;
  /** 同上，对端隐去时：「调用别人：{operation}」 */
  callHidden: string;
  /** 被调的路径也隐去时：「调用别人（{method}，路径登录后可见）」 */
  callPathHidden: string;
  /** 同上，没有方法时 */
  callPathHiddenNoMethod: string;
  /** 「状态码 {code}」 */
  status: string;
}

/** 出错的地方：调用别人出的错写成「调用 对端：操作」（对端隐去时不写对端，路径也隐去时只写方法），其余就是操作 */
export function errorWhere(g: ErrorNameParts, w: ErrorNameWords): string {
  if (!g.call) return g.operation;
  if (g.operationHidden) return g.method ? fill(w.callPathHidden, { method: g.method }) : w.callPathHiddenNoMethod;
  return g.peer ? fill(w.call, { peer: g.peer, operation: g.operation }) : fill(w.callHidden, { operation: g.operation });
}

/** 标题：有错误类型时是类型，没有时是出错的地方（不再写「未标类型」） */
export function errorTitle(g: ErrorNameParts, w: ErrorNameWords): string {
  return g.type || errorWhere(g, w);
}

/** 标题下面那一行：标题是类型时补上出错的地方；再接状态码与一句错误信息（有的才写） */
export function errorSubline(g: ErrorNameParts, w: ErrorNameWords, message = ""): string {
  return [g.type ? errorWhere(g, w) : "", g.statusCode ? fill(w.status, { code: g.statusCode }) : "", message].filter(Boolean).join(" · ");
}

/** 错误详情「问 AtlHyper」带进提问页的那句：有类型时用 template（服务、类型、接口），没有时用 noTypeTemplate（服务、出错的地方） */
export function errorAskDraft(g: ErrorNameParts & { service: string }, template: string, noTypeTemplate: string, w: ErrorNameWords): string {
  if (!g.type) return fill(noTypeTemplate, { service: g.service, operation: errorWhere(g, w) });
  return fill(template, { service: g.service, type: g.type, operation: errorWhere(g, w) });
}
