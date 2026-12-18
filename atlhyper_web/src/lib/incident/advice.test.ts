import { describe, expect, it } from "vitest";
import { adviceNote, adviceWrittenAt, otherAdviceMode, type AdviceTexts } from "./advice";

const texts: AdviceTexts = {
  writtenAt: "{time} 写的",
  recovered: "这是 {time} 时的建议；事件 {since} 已恢复",
  closed: "这是 {time} 时的建议；事件之后已关闭",
  earlier_round: "上一轮（{time}）；{since} 起新的一轮",
};
const fmt = (iso: string) => `<${iso}>`;

describe("adviceNote", () => {
  it("按后端给的码取说法、填写建议与变化的时刻", () => {
    const x = { startedAt: "2026-12-08T02:20:00Z", adviceChangedAt: "2026-12-08T02:29:00Z" };
    expect(adviceNote({ ...x, adviceStatus: "recovered" }, texts, fmt)).toBe("这是 <2026-12-08T02:20:00Z> 时的建议；事件 <2026-12-08T02:29:00Z> 已恢复");
    expect(adviceNote({ ...x, adviceStatus: "closed" }, texts, fmt)).toBe("这是 <2026-12-08T02:20:00Z> 时的建议；事件之后已关闭");
    expect(adviceNote({ ...x, adviceStatus: "earlier_round" }, texts, fmt)).toBe("上一轮（<2026-12-08T02:20:00Z>）；<2026-12-08T02:29:00Z> 起新的一轮");
  });

  it("照常、没有结论、旧接口没有这一项时不写", () => {
    expect(adviceNote({ startedAt: "2026-12-08T02:20:00Z", adviceStatus: "current" }, texts, fmt)).toBe("");
    expect(adviceNote({ startedAt: "", adviceStatus: "" }, texts, fmt)).toBe("");
    expect(adviceNote({ startedAt: "2026-12-08T02:20:00Z" }, texts, fmt)).toBe("");
  });

  it("写的时刻", () => {
    expect(adviceWrittenAt({ startedAt: "2026-12-08T02:20:00Z" }, texts, fmt)).toBe("<2026-12-08T02:20:00Z> 写的");
    expect(adviceWrittenAt({ startedAt: "" }, texts, fmt)).toBe("");
  });
});

describe("otherAdviceMode", () => {
  const p = (change: boolean) => ({ change: change ? {} : null });
  it("调查结论已出：建议已在调查卡的「下一步」里逐条列出，这里只留一句指过去的话", () => {
    expect(otherAdviceMode({ status: "done", proposals: [p(false), p(true)] })).toBe("pointer");
  });
  it("结论没出（进行中、失败、没调查）时照旧逐条列", () => {
    expect(otherAdviceMode({ status: "running", proposals: [p(false)] })).toBe("list");
    expect(otherAdviceMode({ status: "failed", proposals: [p(false)] })).toBe("list");
  });
  it("没有没法直接执行的建议：什么都不出", () => {
    expect(otherAdviceMode({ status: "done", proposals: [p(true)] })).toBe("none");
    expect(otherAdviceMode(undefined)).toBe("none");
  });
});
