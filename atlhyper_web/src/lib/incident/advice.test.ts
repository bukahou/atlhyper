import { describe, expect, it } from "vitest";
import { adviceNote, adviceWrittenAt, conclusionNote, type AdviceTexts } from "./advice";

const texts: AdviceTexts = {
  writtenAt: "{time} 写的",
  recovered: "这是 {time} 时的建议；事件 {since} 已恢复",
  closed: "这是 {time} 时的建议；事件之后已关闭",
  earlier_round: "上一轮（{time}）；{since} 起新的一轮",
};
const fmt = (iso: string) => `<${iso}>`;

/** 一写完就看：按几点的情况查的与写完的时刻相同，之后没变过 */
const base = { startedAt: "2026-12-08T02:20:00Z", evidenceAt: "2026-12-08T02:20:00Z", adviceStatus: "current" as const, adviceChangedAt: "" };

describe("adviceNote", () => {
  it("按后端给的码取说法、填写建议与变化的时刻", () => {
    const x = { ...base, adviceChangedAt: "2026-12-08T02:29:00Z" };
    expect(adviceNote({ ...x, adviceStatus: "recovered" }, texts, fmt)).toBe("这是 <2026-12-08T02:20:00Z> 时的建议；事件 <2026-12-08T02:29:00Z> 已恢复");
    expect(adviceNote({ ...x, adviceStatus: "closed" }, texts, fmt)).toBe("这是 <2026-12-08T02:20:00Z> 时的建议；事件之后已关闭");
    expect(adviceNote({ ...x, adviceStatus: "earlier_round" }, texts, fmt)).toBe("上一轮（<2026-12-08T02:20:00Z>）；<2026-12-08T02:29:00Z> 起新的一轮");
  });

  it("照常、没有结论时不写", () => {
    expect(adviceNote(base, texts, fmt)).toBe("");
    expect(adviceNote({ ...base, startedAt: "", evidenceAt: "", adviceStatus: "" }, texts, fmt)).toBe("");
  });

  it("写的时刻", () => {
    expect(adviceWrittenAt(base, texts, fmt)).toBe("<2026-12-08T02:20:00Z> 写的");
    expect(adviceWrittenAt({ ...base, startedAt: "" }, texts, fmt)).toBe("");
  });

  it("按取证据的时刻写，不按写完的时刻", () => {
    const x = { ...base, startedAt: "2026-12-08T02:31:00Z", adviceStatus: "closed" as const };
    expect(adviceNote(x, texts, fmt)).toBe("这是 <2026-12-08T02:20:00Z> 时的建议；事件之后已关闭");
  });
});

describe("conclusionNote", () => {
  const asOf = { recovered: "{time} 没查完就恢复了", recurred: "{time} 没查完就又一轮", earlier_round: "上一轮 {time}，{since} 起新的一轮" };
  const x = { startedAt: "2026-12-08T02:31:00Z", evidenceAt: "2026-12-08T02:20:00Z", adviceChangedAt: "2026-12-08T02:29:00Z" };

  it("查的时候就变了的先说这个，再说是不是上一轮的", () => {
    expect(conclusionNote({ ...x, outdated: "recovered", adviceStatus: "recovered" }, asOf, fmt)).toBe("<2026-12-08T02:20:00Z> 没查完就恢复了");
    expect(conclusionNote({ ...x, outdated: "recurred", adviceStatus: "earlier_round" }, asOf, fmt)).toBe("<2026-12-08T02:20:00Z> 没查完就又一轮");
    expect(conclusionNote({ ...x, outdated: "", adviceStatus: "earlier_round" }, asOf, fmt)).toBe("上一轮 <2026-12-08T02:20:00Z>，<2026-12-08T02:29:00Z> 起新的一轮");
  });

  it("还是这一轮、查完之后才恢复的不说", () => {
    expect(conclusionNote({ ...x, outdated: "", adviceStatus: "current" }, asOf, fmt)).toBe("");
    expect(conclusionNote({ ...x, outdated: "", adviceStatus: "recovered" }, asOf, fmt)).toBe("");
  });
});
