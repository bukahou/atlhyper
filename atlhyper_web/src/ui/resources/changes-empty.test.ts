import { describe, expect, it } from "vitest";
import { shortDateTime } from "@/lib/format/time";
import { changesEmptyText } from "./changes-empty";

describe("变更列表空着时写什么", () => {
  it("一直在看、还没取到数据：照旧", () => {
    expect(changesEmptyText({}, "没有变更", "{at} 起")).toBe("没有变更");
    expect(changesEmptyText(undefined, "没有变更", "{at} 起")).toBe("没有变更");
  });
  it("这段时间里才开始看：写从什么时候开始", () => {
    const at = "2026-01-10T11:50:00Z";
    expect(changesEmptyText({ recordedSince: at }, "没有变更", "{at} 起")).toBe(`${shortDateTime(at, new Date())} 起`);
  });
});
