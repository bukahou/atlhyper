import { describe, expect, it } from "vitest";
import type { Message, StreamSegment } from "@/types/ai-chat";
import { liveTurn, turnsOf } from "./thread";

const msg = (m: Partial<Message> & Pick<Message, "id" | "role">): Message => ({ conversationId: 1, content: "", createdAt: "2026-12-01T03:00:00Z", ...m });

describe("turnsOf", () => {
  it("每个问题后面跟着工具（配上结果）与最后的回答", () => {
    const turns = turnsOf([
      msg({ id: 1, role: "user", content: "为什么慢？" }),
      msg({ id: 2, role: "assistant", content: "我先看看", toolCalls: [{ id: "c1", name: "get_cluster_risk", params: "{}", target: "" }] }),
      msg({ id: 3, role: "tool", toolResult: { callId: "c1", name: "get_cluster_risk", content: "x".repeat(300) } }),
      msg({ id: 31, role: "assistant", content: "", toolCalls: [{ id: "f1", name: "show_figure", params: "{}", target: "inc-1" }] }),
      msg({ id: 32, role: "tool", toolResult: { callId: "f1", name: "show_figure", content: "已放图" }, figure: { kind: "chain" } }),
      msg({ id: 4, role: "assistant", content: "内存不够" }),
      msg({ id: 5, role: "user", content: "怎么办？" }),
      msg({ id: 6, role: "assistant", content: "调大上限" }),
    ]);
    expect(turns).toHaveLength(2);
    expect(turns[0].steps).toHaveLength(2);
    expect(turns[0].figures).toEqual([{ key: "f1", figure: { kind: "chain" } }]);
    expect(turns[0].steps[0].result?.endsWith("…")).toBe(true);
    expect(turns[0].steps.map((x) => x.target)).toEqual(["", "inc-1"]);
    expect(turns[0].answer).toBe("内存不够");
    expect(turns[1].answer).toBe("调大上限");
  });
});

describe("turnsOf · 没给出来的一步", () => {
  it("带 withheld 的结果：不显示内容（后端已给空串），记下原因", () => {
    const turns = turnsOf([
      msg({ id: 1, role: "user", content: "web-1 为什么起不来？" }),
      msg({ id: 2, role: "assistant", content: "", toolCalls: [{ id: "c1", name: "query_cluster", params: "{}", target: "shop/web-1" }, { id: "c2", name: "query_logs", params: "{}", target: "" }] }),
      msg({ id: 3, role: "tool", toolResult: { callId: "c1", name: "query_cluster", content: "", withheld: { reason: "sensitivity", label: "container_logs" } } }),
      msg({ id: 4, role: "tool", toolResult: { callId: "c2", name: "query_logs", content: "日志" } }),
    ]);
    expect(turns[0].steps[0]).toMatchObject({ result: "", withheld: { reason: "sensitivity", label: "container_logs" } });
    expect(turns[0].steps[1]).toMatchObject({ result: "日志", withheld: null });
  });
});

describe("liveTurn", () => {
  it("调了工具的那几轮的文字不算回答；最后一轮的文字才是", () => {
    const segs: StreamSegment[] = [
      { type: "text", round: 1, content: "先查" },
      { type: "tool_call", round: 1, callId: "c1", tool: "query_cluster", target: "shop/web-1" },
      { type: "tool_result", round: 1, callId: "c1", content: "ok", isError: true },
      { type: "figure", round: 1, callId: "c1", figure: { kind: "series" } },
      { type: "text", round: 2, content: "结论：" },
      { type: "text", round: 2, content: "内存不够" },
    ];
    const t = liveTurn({ question: "为什么慢？", questionRedacted: 0, at: "2026-12-01T03:00:00Z" }, segs);
    expect(t.steps).toEqual([{ callId: "c1", tool: "query_cluster", target: "shop/web-1", result: "ok", failed: true, failureKind: "", withheld: null, redacted: 0, narrowed: null }]);
    expect(t.answer).toBe("结论：内存不够");
    expect(t.figures).toHaveLength(1);
    expect(liveTurn({ question: "q", questionRedacted: 0, at: "t" }, segs.slice(0, 2)).answer).toBe("");
    expect(t.notices).toEqual([]);
  });
  it("没交给 AI 的一步：带后端给的原因、类别与对象，结果为空", () => {
    const withheld = { reason: "ceiling" as const, label: "container_logs" as const, viewAt: { kind: "pod", namespace: "shop", name: "web-1" } };
    const t = liveTurn({ question: "q", questionRedacted: 0, at: "t" }, [
      { type: "tool_call", round: 1, callId: "c1", tool: "query_cluster", target: "shop/web-1" },
      { type: "tool_result", round: 1, callId: "c1", content: "这部分内容不交给 AI：容器日志。", isError: true, withheld },
    ]);
    expect(t.steps[0]).toMatchObject({ result: "", failed: true, withheld });
  });
  it("后端给的提示收进这一轮，不重复", () => {
    const t = liveTurn({ question: "q", questionRedacted: 0, at: "t" }, [
      { type: "notice", round: 2, notice: "historyTrimmed" },
      { type: "notice", round: 3, notice: "historyTrimmed" },
      { type: "notice", round: 3, notice: "toolCallsCapped" },
    ]);
    expect(t.notices).toEqual(["historyTrimmed", "toolCallsCapped"]);
  });
});

describe("引用的数据", () => {
  const refs = { refs: [{ kind: "pod" as const, namespace: "data", name: "db-0", metric: "pod.status" as const, value: 6, of: null, unit: "count" as const, status: "CrashLoopBackOff", severity: "", points: [] }], actions: [] };
  it("历史：跟着最终回答", () => {
    const turns = turnsOf([msg({ id: 1, role: "user", content: "q" }), msg({ id: 2, role: "assistant", content: "a", refs })]);
    expect(turns[0].refs).toEqual(refs);
    expect(turnsOf([msg({ id: 1, role: "user", content: "q" }), msg({ id: 2, role: "assistant", content: "a" })])[0].refs).toBeNull();
  });
  it("正在输出：refs 分段", () => {
    expect(liveTurn({ question: "q", questionRedacted: 0, at: "t" }, [{ type: "text", round: 1, content: "a" }, { type: "refs", refs }]).refs).toEqual(refs);
  });
});

describe("出口兜底的计数", () => {
  it("历史与正在输出的一步都带后端给的遮挡处数；没给为 0", () => {
    const turns = turnsOf([
      msg({ id: 1, role: "user", content: "最近的错误日志" }),
      msg({ id: 2, role: "assistant", content: "", toolCalls: [{ id: "c1", name: "query_logs", params: "{}", target: "" }, { id: "c2", name: "query_logs", params: "{}", target: "" }] }),
      msg({ id: 3, role: "tool", toolResult: { callId: "c1", name: "query_logs", content: "dial <REDACTED:url_userinfo>", redacted: 2 } }),
      msg({ id: 4, role: "tool", toolResult: { callId: "c2", name: "query_logs", content: "ok" } }),
    ]);
    expect(turns[0].steps.map((s) => s.redacted)).toEqual([2, 0]);
    const live = liveTurn({ question: "q", questionRedacted: 0, at: "t" }, [
      { type: "tool_call", round: 1, callId: "c1", tool: "query_logs" },
      { type: "tool_result", round: 1, callId: "c1", content: "x", redacted: 1, narrowed: { attributes: 3, fields: 0, rows: 1 } },
    ]);
    expect(live.steps[0].redacted).toBe(1);
    expect(live.steps[0].narrowed).toEqual({ attributes: 3, fields: 0, rows: 1 });
    expect(turns[0].steps[1].narrowed).toBeNull();
  });
});

describe("失败的类别", () => {
  it("流里与历史里都按后端给的类别记下（页面写「对象不存在」等）", () => {
    const live = liveTurn({ question: "q", questionRedacted: 0, at: "t" }, [
      { type: "tool_call", round: 1, callId: "c1", tool: "query_cluster" },
      { type: "tool_result", round: 1, callId: "c1", content: "x", isError: true, errorKind: "not_found" },
    ]);
    expect(live.steps[0].failureKind).toBe("not_found");
    const history = turnsOf([
      { id: 1, conversationId: 1, role: "user", content: "q", createdAt: "t" },
      { id: 2, conversationId: 1, role: "assistant", content: "", toolCalls: [{ id: "c1", name: "query_cluster", params: "{}", target: "" }], createdAt: "t" },
      { id: 3, conversationId: 1, role: "tool", content: "", toolResult: { callId: "c1", name: "query_cluster", content: "x", isError: true, errorKind: "not_found" }, createdAt: "t" },
    ] as never);
    expect(history[0].steps[0].failureKind).toBe("not_found");
  });
});

describe("turnsOf · 随回答存下的结束原因", () => {
  it("最终回答带结束原因与「有别的部分没存上」时这一轮带上；以前存的回答没有这两项时与现在一样", () => {
    const turns = turnsOf([
      msg({ id: 1, role: "user", content: "以前的问题" }),
      msg({ id: 2, role: "assistant", content: "以前的回答" }),
      msg({ id: 3, role: "user", content: "新的问题" }),
      msg({ id: 4, role: "assistant", content: "前半段", end: "output_truncated", notSaved: true }),
    ]);
    expect(turns[0].end).toBeNull();
    expect(turns[0].incomplete).toBe(false);
    expect(turns[1].end).toBe("output_truncated");
    expect(turns[1].incomplete).toBe(true);
    expect(liveTurn({ question: "q", questionRedacted: 0, at: "2026-12-01T03:00:00Z" }, []).end).toBeNull();
  });
});
