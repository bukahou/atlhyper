import type { ChatEnd, ChatStats, Message, StreamSegment } from "@/types/ai-chat";

/** 一次流式回答的状态。它属于某一个对话：看别的对话时不显示 */
export interface ChatStreamState {
  /** 这条流的编号。事件只作用于编号相同的流，被新流取代后旧流的事件一律忽略 */
  streamId: number;
  conversationId: number;
  /** 回答还在输出 */
  streaming: boolean;
  /** 用户点了停止生成 */
  stopped: boolean;
  /**
   * 回答期间显示的消息：发送那一刻已有的消息 + 刚发出去的用户消息。
   * 回答正常结束、消息历史重新取完之后置为 null，改回显示服务端的历史 ——
   * 这样回答期间无论消息历史怎么重取，刚发的那条都不会显示两遍。
   */
  messagesWhileStreaming: Message[] | null;
  segments: StreamSegment[];
  /** 回答结束后的用量统计 */
  stats?: ChatStats;
  /** 回答为什么停（后端给的码） */
  end?: ChatEnd;
  /** 这一次有没存进库的：历史重取完也不换掉流里的内容（那是唯一的一份） */
  notSaved?: boolean;
}

export type ChatStreamEvent =
  | { type: "segment"; streamId: number; segment: StreamSegment }
  | { type: "done"; streamId: number; stats: ChatStats | undefined; end?: ChatEnd; notSaved?: boolean }
  /** 正常结束后消息历史已重新取完：改回显示服务端历史（有没存上的时不换） */
  | { type: "historyReloaded"; streamId: number }
  | { type: "error"; streamId: number; message: string; code?: string; budget?: StreamSegment["budget"] }
  | { type: "stopped"; streamId: number }
  /** 丢弃已经结束的流的残留；还在输出的流不动 —— 它属于自己的对话，切回去还能看到 */
  | { type: "discardFinished" };

export function startChatStream(
  streamId: number,
  conversationId: number,
  displayedMessages: Message[],
  userMessage: Message,
): ChatStreamState {
  return {
    streamId,
    conversationId,
    streaming: true,
    stopped: false,
    messagesWhileStreaming: [...displayedMessages, userMessage],
    segments: [],
  };
}

/** 刚发出去的那句话（最后一条）里换了几处，记在那条消息上，与历史里带的是同一项 */
function markQuestion(messages: Message[] | null, redacted: number | undefined): Message[] | null {
  return messages?.map((m, i) => (i === messages.length - 1 ? { ...m, redacted } : m)) ?? null;
}

/**
 * 流式回答的状态迁移。
 *
 * 「这个事件属于不属于当前这条流」只按状态里的 streamId 判断：React 会把函数式更新
 * 推迟到下一次渲染才执行，执行那一刻再去读外部的可变引用（如中止控制器）结果已经变了。
 */
export function reduceChatStream(current: ChatStreamState | null, event: ChatStreamEvent): ChatStreamState | null {
  if (current === null) return null;
  if (event.type === "discardFinished") return current.streaming ? current : null;
  if (event.streamId !== current.streamId) return current;

  switch (event.type) {
    case "segment":
      if (event.segment.type === "question") return { ...current, messagesWhileStreaming: markQuestion(current.messagesWhileStreaming, event.segment.redacted) };
      return { ...current, segments: [...current.segments, event.segment] };
    case "done":
      return { ...current, streaming: false, stats: event.stats, end: event.end, notSaved: event.notSaved };
    case "historyReloaded":
      if (current.notSaved) return current; // 库里缺这一部分：留着流里的，⛔ 不清掉唯一的一份
      return { ...current, messagesWhileStreaming: null, segments: [] };
    case "error":
      return {
        ...current,
        streaming: false,
        segments: [...current.segments, { type: "error", content: event.message, ...(event.code ? { code: event.code } : {}), ...(event.budget ? { budget: event.budget } : {}) }],
      };
    case "stopped":
      return { ...current, streaming: false, stopped: true };
  }
}
