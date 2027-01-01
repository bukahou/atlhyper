// AI Chat 类型定义 (前端)
import type { components } from "./api.gen";

type Schemas = components["schemas"];

/** 一步工具结果没给出来的原因（后端按留存、权限、保留期判定后给出；前端只按 reason / label 出文案） */
export type ToolWithheld = components["schemas"]["AIToolWithheld"];

/** 来源 AI 的查询按共用名单去掉了什么（后端给的计数，前端只显示） */
export type ToolNarrowed = components["schemas"]["AINarrowed"];

export type Conversation = Schemas["AIConversation"];

export type Message = Schemas["AIChatMessage"];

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
export type ChatBudgetExhaustion = Schemas["AIBudgetExhaustion"];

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
  /** error：错误码（与 AI 接口的 code 同一套，见 lib/ai/ai-error），文案前端出 */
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
export type AnswerFigure = Schemas["AIChatFigure"];

/** 回答引用过的一个对象（对齐后端 model.ChatRef）：回答结束时取的现在的值与最近的曲线 */
export type ChatRef = Schemas["AIChatChatRef"];

/** 「你还可以」的按钮（对齐后端 model.ChatAction）；scale 只在存下的旧回答里还有 */
export type ChatAction = Schemas["AIChatAction"];

export type ChatRefs = Schemas["AIChatChatRefs"];
