// AI Chat 类型定义 (前端)
import type { components } from "./api.gen";

/** 一步工具结果没给出来的原因（后端按留存、权限、保留期判定后给出；前端只按 reason / label 出文案） */
export type ToolWithheld = components["schemas"]["AIToolWithheld"];

/** 来源 AI 的查询按共用名单去掉了什么（后端给的计数，前端只显示） */
export type ToolNarrowed = components["schemas"]["AINarrowed"];

export interface Conversation {
  id: number;
  clusterId: string;
  title: string;
  messageCount: number;
  // 累计统计
  totalInputTokens: number;  // 累计输入 Token
  totalOutputTokens: number; // 累计输出 Token
  totalToolCalls: number;    // 累计指令数
  createdAt: string;
  updatedAt: string;
}

/** 模型发起的一次工具调用（对齐后端 llm.ToolCall） */
interface ToolCallRecord {
  id: string;
  name: string;
  params: string;
  /** 这次调用看的是什么对象（后端从参数取）；没有对象为空串 */
  target: string;
}

/** 一次工具调用的结果（对齐后端 llm.ToolResult），按 callId 对应到调用 */
interface ToolResultRecord {
  callId: string;
  name: string;
  /** withheld 存在时为空串 */
  content: string;
  isError?: boolean;
  /** 执行失败的类别（not_found / invalid_params / permission_denied …）；成功或旧记录没有 */
  errorKind?: string;
  withheld?: ToolWithheld;
  /** 交给 AI 之前兜底换成占位的疑似凭据处数（后端给）；没换时没有 */
  redacted?: number;
  /** 结果按共用名单去掉了什么（后端给）；什么也没去掉时没有 */
  narrowed?: ToolNarrowed;
}

export interface Message {
  id: number;
  conversationId: number;
  role: "user" | "assistant" | "tool";
  /** user / assistant 的正文；tool 消息为空（结果在 toolResult） */
  content: string;
  /** user：正文是原话，交给 AI 时其中几处疑似凭据换成了占位（后端给）；没换时没有 */
  redacted?: number;
  /** 带工具调用的 assistant 消息 = 一轮 */
  toolCalls?: ToolCallRecord[];
  toolResult?: ToolResultRecord;
  createdAt: string;
  /** tool 消息带的图（当时取的数据，回看时不重新取） */
  figure?: AnswerFigure;
  /** 最终回答引用的对象与「你还可以」的按钮（回答结束时取的值，回看时不重新取） */
  refs?: ChatRefs;
  /** 最终回答为什么停（随回答存下）；其余消息与以前存的回答没有 */
  end?: ChatEnd;
  /** 这次提问有别的部分没存上（只在最终回答上、为真时有） */
  notSaved?: boolean;
}

// 流式渲染段
/** 流里的提示代码（文案在 i18n ui.ask.thread.notices） */
export type StreamNotice = "historyTrimmed" | "toolCallsCapped";

/** 回答为什么停（对齐后端 ai.ChatEnds，done 带）：答完了 / 输出到了上限 / 被安全审核拦下 / 没有结论；文案在 ui.ask.thread.ends */
export type ChatEnd = "answered" | "output_truncated" | "content_filter" | "no_answer";

/** 流正常结束（done）带回的：用量、为什么停、有没有没存上的 */
export interface ChatDone {
  stats?: ChatStats;
  end?: ChatEnd;
  notSaved?: boolean;
}

// 流式渲染段（对齐后端 ai.ChatChunk）
/** 额度用完（错误分段带的）：哪个用途、哪个周期（daily / monthly）、什么时候恢复（UTC，RFC 3339） */
export interface ChatBudgetExhaustion {
  role: string;
  period: "daily" | "monthly";
  resetsAt: string;
}

export interface StreamSegment {
  /** question：提问的话交给 AI 之前换了几处（redacted），换过才有、在最前面 */
  type: "question" | "text" | "tool_call" | "tool_result" | "figure" | "refs" | "notice" | "done" | "error";
  /** 第几次调模型（从 1 开始）：按它分轮 */
  round?: number;
  content?: string;
  /** error 且额度用完：哪个用途、哪个周期、什么时候恢复 */
  budget?: ChatBudgetExhaustion;
  /** tool_call 与 tool_result 按它配对（同一轮可能并行调用同名工具） */
  callId?: string;
  tool?: string;
  params?: string;
  /** tool_call：这次调用看的是什么对象（后端从参数取） */
  target?: string;
  /** tool_result：执行失败 */
  isError?: boolean;
  /** tool_result 执行失败的类别（not_found / invalid_params / permission_denied …），页面按它写 */
  errorKind?: string;
  /** tool_result：这一步没交给 AI（没有执行）的原因与数据类别，文案前端出 */
  withheld?: ToolWithheld;
  /** tool_result：交给 AI 之前兜底换成占位的疑似凭据处数；没换时没有 */
  redacted?: number;
  /** tool_result：结果按共用名单去掉了什么；什么也没去掉时没有 */
  narrowed?: ToolNarrowed;
  notice?: StreamNotice;
  stats?: ChatStats; // done 时返回的统计信息
  /** done：回答为什么停 */
  end?: ChatEnd;
  /** done：这一次的提问或回答有没存进库的（页面保留流里的内容并标明） */
  notSaved?: boolean;
  /** error：错误码（与 AI 接口的 code 同一套，见 lib/ai-error），文案前端出 */
  code?: string;
  /** figure：回答里的一张图（与同 callId 的工具调用对应） */
  figure?: AnswerFigure;
  /** refs：回答引用的对象与按钮（最终回答之后、done 之前） */
  refs?: ChatRefs;
}

// 单次提问的统计信息（后端 done 时返回）
export interface ChatStats {
  rounds: number;          // 思考轮次（AI 调用次数）
  totalToolCalls: number;  // 总指令数（所有轮次的 Tool 调用总数）
  inputTokens: number;     // 输入 Token 数
  outputTokens: number;    // 输出 Token 数
}

/** 回答里单独的一块：故障链、一条最近 1 小时的曲线、一条链路，或按条列的建议（后端 model.Figure） */
export interface AnswerFigure {
  kind: "chain" | "series" | "trace" | "advice";
  /** 依据与没查证过的分开给；basis 为空串时 unchecked 一定有 */
  advice?: { action: string; basis: string; unchecked: string }[];
  chain?: import("@/api/aiops").IncidentChain;
  trace?: import("@/types/model/apm").TraceDetail;
  /** 与 trace 一起：排好的每一步；以前存下的没有 */
  flow?: import("@/types/model/apm").TraceFlow;
  series?: {
    metric: string;
    unit: "percent" | "ms" | "bytes";
    entity: { key: string; kind: string; namespace: string; name: string; host?: string };
    points: { at: string; value: number }[];
  };
}

/** 回答引用过的一个对象（对齐后端 model.ChatRef）：回答结束时取的现在的值与最近的曲线 */
export interface ChatRef {
  kind: "service" | "pod" | "deployment" | "node" | "incident" | "ingress";
  /** 集群级对象（节点）、事件与入口为空串 */
  namespace: string;
  /** 事件为事件编号；入口为域名 */
  name: string;
  metric: "service.p95" | "node.memory" | "pod.status" | "pod.memory" | "deployment.ready" | "incident.state" | "ingress.error_rate";
  value: number | null;
  /** deployment.ready 的期望副本数 */
  of: number | null;
  /** pod.memory：percent 为占上限的百分比，bytes 为字节（没有上限时） */
  unit: "ms" | "percent" | "bytes" | "count" | "";
  /** pod.status / pod.memory：Pod 的原因或 phase（K8s 原样）；incident.state：事件状态代码 */
  status: string;
  /** incident.state：峰值严重度 */
  severity: string;
  /** 最近的曲线（旧 → 新）；没有曲线时为空数组 */
  points: number[];
}

/** 「你还可以」的按钮（对齐后端 model.ChatAction）；scale 只在存下的旧回答里还有 */
export interface ChatAction {
  code: "review_plan" | "view_chain" | "scale";
  /** 这起事件有没有等批准的方案没查出来（code 是 view_chain 时不能当成没有）；存下的旧回答里没有 */
  plansUnread?: boolean;
  /** name：按钮上写的对象名（事件的主体）；at：事件开始的时刻（RFC 3339）。旧回答里都是空串 */
  target: { kind: string; ref: string; name: string; at: string };
}

export interface ChatRefs {
  refs: ChatRef[];
  actions: ChatAction[];
}
