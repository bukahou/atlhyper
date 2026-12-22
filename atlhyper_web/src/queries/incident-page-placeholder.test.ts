import { describe, expect, it } from "vitest";
import { incidentPageQuery } from "./aiops";
import { logHistogramQuery, logPagesQuery } from "./observe-logs";

type Placeholder = (previous: unknown, previousQuery: { queryKey: readonly unknown[] } | undefined) => unknown;

describe("换筛选时不先显示上一个筛选的结果", () => {
  const prev = { incidents: [{ id: "inc-old" }], total: 9 };
  it("事件列表：换筛选不留上一份", () => {
    const opts = incidentPageQuery("cluster-a", 50, "resolved");
    const placeholder = opts.placeholderData as unknown as Placeholder;
    expect(placeholder(prev, { queryKey: incidentPageQuery("cluster-a", 50, "active").queryKey })).toBeUndefined();
    expect(placeholder(prev, { queryKey: incidentPageQuery("cluster-b", 50, "resolved").queryKey })).toBeUndefined();
  });
  it("对照：同一个筛选再加载 N 起时留着上一份", () => {
    const placeholder = incidentPageQuery("cluster-a", 100, "resolved").placeholderData as unknown as Placeholder;
    expect(placeholder(prev, { queryKey: incidentPageQuery("cluster-a", 50, "resolved").queryKey })).toBe(prev);
  });
  it("计划内的那一段与正常的那一份互不当占位", () => {
    const placeholder = incidentPageQuery("cluster-a", 100, "resolved", "only").placeholderData as unknown as Placeholder;
    expect(placeholder(prev, { queryKey: incidentPageQuery("cluster-a", 50, "resolved").queryKey })).toBeUndefined();
    expect(placeholder(prev, { queryKey: incidentPageQuery("cluster-a", 50, "resolved", "only").queryKey })).toBe(prev);
  });
  it("日志正文与直方图：没有跨条件的占位", () => {
    expect(logPagesQuery("cluster-a", { query: "new" } as never, true, true).placeholderData).toBeUndefined();
    expect(logHistogramQuery("cluster-a", { query: "new" } as never).placeholderData).toBeUndefined();
  });
});
