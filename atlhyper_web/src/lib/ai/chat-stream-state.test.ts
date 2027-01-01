import { describe, expect, it } from "vitest";
import type { Message } from "@/types/ai-chat";
import {
  type ChatStreamEvent,
  type ChatStreamState,
  reduceChatStream,
  startChatStream,
} from "./chat-stream-state";

const history: Message[] = [
  { id: 1, conversationId: 7, role: "user", content: "之前的问题", createdAt: "2026-11-19T00:00:00Z" },
];
const userMessage: Message = {
  id: 2,
  conversationId: 7,
  role: "user",
  content: "节点状态怎么样",
  createdAt: "2026-11-19T00:01:00Z",
};

function apply(state: ChatStreamState | null, events: ChatStreamEvent[]) {
  return events.reduce(reduceChatStream, state);
}

describe("reduceChatStream", () => {
  it("回答结束、历史重取完后，改回显示服务端历史（临时消息与分段清空）", () => {
    const started = startChatStream(1, 7, history, userMessage);
    const finished = apply(started, [
      { type: "segment", streamId: 1, segment: { type: "text", content: "一切正常" } },
      { type: "done", streamId: 1, stats: { rounds: 0, totalToolCalls: 0, inputTokens: 10, outputTokens: 5 } },
      { type: "historyReloaded", streamId: 1 },
    ]);
    expect(finished).not.toBeNull();
    expect(finished!.streaming).toBe(false);
    expect(finished!.messagesWhileStreaming).toBeNull();
    expect(finished!.segments).toEqual([]);
    expect(finished!.stats?.outputTokens).toBe(5);
  });

  it("提问的话里换过几处：记在刚发的那条消息上，不当成回答的一段", () => {
    const state = apply(startChatStream(1, 7, history, userMessage), [
      { type: "segment", streamId: 1, segment: { type: "question", redacted: 2 } },
      { type: "segment", streamId: 1, segment: { type: "text", content: "一切正常" } },
    ]);
    expect(state!.messagesWhileStreaming!.map((m) => m.redacted)).toEqual([undefined, 2]);
    expect(state!.segments.map((x) => x.type)).toEqual(["text"]);
  });

  it("回答没存上：历史重取完也不清掉流里的回答与提问（唯一的一份），并记下没存上与为什么停", () => {
    const started = startChatStream(1, 7, history, userMessage);
    const kept = apply(started, [
      { type: "segment", streamId: 1, segment: { type: "text", content: "一切正常" } },
      { type: "done", streamId: 1, stats: { rounds: 0, totalToolCalls: 0, inputTokens: 10, outputTokens: 5 }, end: "output_truncated", notSaved: true },
      { type: "historyReloaded", streamId: 1 },
    ]);
    expect(kept!.streaming).toBe(false);
    expect(kept!.notSaved).toBe(true);
    expect(kept!.end).toBe("output_truncated");
    expect(kept!.messagesWhileStreaming).toEqual([...history, userMessage]);
    expect(kept!.segments).toEqual([{ type: "text", content: "一切正常" }]);
  });

  it("存上了但没答完：历史照常换成服务端的，结束原因留着（阳性对照：存上了就换）", () => {
    const started = startChatStream(1, 7, history, userMessage);
    const swapped = apply(started, [
      { type: "segment", streamId: 1, segment: { type: "text", content: "前半段" } },
      { type: "done", streamId: 1, stats: undefined, end: "no_answer" },
      { type: "historyReloaded", streamId: 1 },
    ]);
    expect(swapped!.messagesWhileStreaming).toBeNull();
    expect(swapped!.segments).toEqual([]);
    expect(swapped!.end).toBe("no_answer");
    expect(swapped!.notSaved).toBeFalsy();
  });

  it("旧流的事件不影响新流", () => {
    const second = startChatStream(2, 7, history, userMessage);
    const state = apply(second, [
      { type: "segment", streamId: 1, segment: { type: "text", content: "旧回答" } },
      { type: "done", streamId: 1, stats: undefined },
      { type: "historyReloaded", streamId: 1 },
      { type: "error", streamId: 1, message: "旧错误" },
    ]);
    expect(state).toEqual(second);
  });

  it("停止生成：保留已输出的内容并标记已停止", () => {
    const state = apply(startChatStream(1, 7, history, userMessage), [
      { type: "segment", streamId: 1, segment: { type: "text", content: "正在查" } },
      { type: "stopped", streamId: 1 },
    ]);
    expect(state!.streaming).toBe(false);
    expect(state!.stopped).toBe(true);
    expect(state!.segments).toEqual([{ type: "text", content: "正在查" }]);
  });

  it("出错：保留已输出的内容并追加错误分段", () => {
    const state = apply(startChatStream(1, 7, history, userMessage), [
      { type: "segment", streamId: 1, segment: { type: "text", content: "一半" } },
      { type: "error", streamId: 1, message: "AI 服务错误" },
    ]);
    expect(state!.streaming).toBe(false);
    expect(state!.segments.at(-1)).toEqual({ type: "error", content: "AI 服务错误" });
  });

  it("丢弃残留：结束了的流清掉，还在输出的流保留", () => {
    const streaming = startChatStream(1, 7, history, userMessage);
    expect(reduceChatStream(streaming, { type: "discardFinished" })).toBe(streaming);
    const stopped = reduceChatStream(streaming, { type: "stopped", streamId: 1 });
    expect(reduceChatStream(stopped, { type: "discardFinished" })).toBeNull();
  });
});

describe("出错的分段带上错误码与额度", () => {
  it("错误码与额度用完的详情留在分段上（页面按它写，不靠那句兜底的话）", () => {
    const budget = { role: "chat", period: "daily" as const, limit: "calls" as const, resetsAt: "2026-12-07T00:00:00Z" };
    const state = reduceChatStream(startChatStream(1, 7, [], { id: 0, conversationId: 7, role: "user", content: "q", createdAt: "" } as never), {
      type: "error", streamId: 1, message: "额度用完了", code: "ai_budget_exhausted", budget,
    });
    expect(state!.segments.at(-1)).toEqual({ type: "error", content: "额度用完了", code: "ai_budget_exhausted", budget });
  });
});
