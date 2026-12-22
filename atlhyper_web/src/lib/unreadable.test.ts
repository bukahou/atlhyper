import { describe, expect, it } from "vitest";
import { isUnreadable, listField, UnreadableResponse, withFields } from "./unreadable";

describe("回应里缺东西", () => {
  it("列表：没给这一项算读不了，null 与空列表照空列表算", () => {
    expect(() => listField(undefined)).toThrow(UnreadableResponse);
    expect(listField(null)).toEqual([]);
    expect(listField([])).toEqual([]);
    expect(listField([1])).toEqual([1]);
  });

  it("离不开的几项缺一项就算读不了；值是 null、0、空串都算给了", () => {
    expect(() => withFields({ items: [], summary: undefined }, "items", "summary")).toThrow(UnreadableResponse);
    expect(() => withFields(undefined as { items: [] } | undefined, "items")).toThrow(UnreadableResponse);
    const full = { items: null, total: 0, note: "" };
    expect(withFields(full, "items", "total", "note")).toBe(full);
  });

  it("页面按「没取到」处理这种错误", () => {
    expect(isUnreadable(new UnreadableResponse("x"))).toBe(true);
    expect(isUnreadable(new Error("x"))).toBe(false);
  });
});
