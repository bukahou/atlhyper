/**
 * 把对话的消息排成「一问一答」：每个用户问题后面跟着这一轮调过的工具（配上结果）与最后的回答。
 * 历史消息与正在输出的分段用同一个结构，界面只管画。纯函数，不做判断。
 */
import type { AnswerFigure, ChatEnd, ChatRefs, Message, StreamNotice, StreamSegment, ToolNarrowed, ToolWithheld } from "@/types/ai-chat";

export interface ThreadStep {
  callId: string;
  tool: string;
  /** 这一步看的是什么对象（后端给）；没有为空串 */
  target: string;
  /** 结果的开头一段；还没回来为 null；没给出来时为空串（原因在 withheld） */
  result: string | null;
  failed: boolean;
  /** 失败的类别（后端给：not_found / invalid_params / permission_denied …）；没失败或旧记录为空串 */
  failureKind: string;
  /** 结果没给出来的原因（后端给）；照常给时为 null */
  withheld: ToolWithheld | null;
  /** 交给 AI 之前兜底换成占位的疑似凭据处数（后端给）；没换为 0 */
  redacted: number;
  /** 结果按共用名单去掉了什么（后端给）；什么也没去掉为 null */
  narrowed: ToolNarrowed | null;
}

export interface ThreadTurn {
  key: string;
  question: string;
  /** 提问的话交给 AI 时换成占位的疑似凭据处数（后端给）；question 是原话 */
  questionRedacted: number;
  at: string;
  steps: ThreadStep[];
  /** 最后的回答（不调工具的那一段文字）；还没有为空串 */
  answer: string;
  /** 这一轮里放的图（show_figure 的结果），按出现的先后 */
  figures: { key: string; figure: AnswerFigure }[];
  /** 回答引用的对象与按钮；没有为 null */
  refs: ChatRefs | null;
  /** 输出时后端给的提示（省略了较早的对话、工具调用到了上限），不重复；只在正在输出的这一轮有，历史里不存 */
  notices: StreamNotice[];
  /** 回答为什么停（随最终回答存下的码，后端给）；正在输出的这一轮与以前存的回答为 null（正在输出的由流的状态写） */
  end: ChatEnd | null;
  /** 这次提问有别的部分没存上（后端随最终回答存下），这段历史可能不全 */
  incomplete: boolean;
}

const RESULT_HEAD = 160;
const head = (s: string) => (s.length > RESULT_HEAD ? `${s.slice(0, RESULT_HEAD)}…` : s);

/** 历史消息 → 一问一答 */
export function turnsOf(messages: Message[]): ThreadTurn[] {
  const turns: ThreadTurn[] = [];
  let cur: ThreadTurn | null = null;
  for (const m of messages) {
    if (m.role === "user") {
      cur = { key: `m${m.id}`, question: m.content, questionRedacted: m.redacted ?? 0, at: m.createdAt, steps: [], answer: "", figures: [], refs: null, notices: [], end: null, incomplete: false };
      turns.push(cur);
      continue;
    }
    if (!cur) continue;
    if (m.role === "assistant") {
      if (m.toolCalls && m.toolCalls.length > 0) {
        for (const c of m.toolCalls) cur.steps.push({ callId: c.id, tool: c.name, target: c.target ?? "", result: null, failed: false, failureKind: "", withheld: null, redacted: 0, narrowed: null });
      } else if (m.content) {
        cur.answer = m.content;
        cur.refs = m.refs ?? null;
        cur.end = m.end ?? null;
        cur.incomplete = m.notSaved === true;
      }
    } else if (m.role === "tool" && m.toolResult) {
      const step = cur.steps.find((s) => s.callId === m.toolResult!.callId);
      if (step) {
        step.withheld = m.toolResult.withheld ?? null;
        step.result = step.withheld ? "" : head(m.toolResult.content);
        step.failed = m.toolResult.isError === true;
        step.failureKind = m.toolResult.errorKind ?? "";
        step.redacted = m.toolResult.redacted ?? 0;
        step.narrowed = m.toolResult.narrowed ?? null;
      }
      if (m.figure) cur.figures.push({ key: m.toolResult.callId, figure: m.figure });
    }
  }
  return turns;
}

/** 正在输出的分段 → 这一轮的工具与回答（调了工具的那几轮的文字是过程，不算回答） */
export function liveTurn({ question, questionRedacted, at }: Pick<ThreadTurn, "question" | "questionRedacted" | "at">, segments: StreamSegment[]): ThreadTurn {
  const turn: ThreadTurn = { key: "live", question, questionRedacted, at, steps: [], answer: "", figures: [], refs: null, notices: [], end: null, incomplete: false };
  const textByRound = new Map<number, string>();
  const roundsWithTools = new Set<number>();
  for (const seg of segments) {
    const round = seg.round ?? 0;
    if (seg.type === "text") textByRound.set(round, (textByRound.get(round) ?? "") + (seg.content ?? ""));
    else if (seg.type === "tool_call") {
      roundsWithTools.add(round);
      turn.steps.push({ callId: seg.callId ?? `${round}-${turn.steps.length}`, tool: seg.tool ?? "", target: seg.target ?? "", result: null, failed: false, failureKind: "", withheld: null, redacted: 0, narrowed: null });
    } else if (seg.type === "refs" && seg.refs) {
      turn.refs = seg.refs;
    } else if (seg.type === "notice" && seg.notice) {
      if (!turn.notices.includes(seg.notice)) turn.notices.push(seg.notice);
    } else if (seg.type === "figure" && seg.figure) {
      turn.figures.push({ key: seg.callId ?? `f${turn.figures.length}`, figure: seg.figure });
    } else if (seg.type === "tool_result") {
      const step = turn.steps.find((s) => s.callId === seg.callId);
      if (step) {
        step.withheld = seg.withheld ?? null;
        step.result = step.withheld ? "" : head(seg.content ?? "");
        step.failed = seg.isError === true;
        step.failureKind = seg.errorKind ?? "";
        step.redacted = seg.redacted ?? 0;
        step.narrowed = seg.narrowed ?? null;
      }
    }
  }
  const last = Math.max(-1, ...textByRound.keys());
  if (last >= 0 && !roundsWithTools.has(last)) turn.answer = textByRound.get(last) ?? "";
  return turn;
}
