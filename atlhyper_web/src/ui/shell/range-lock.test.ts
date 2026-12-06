import { describe, expect, it } from "vitest";
import { rangeLockStore } from "./range-lock";
import { uiRangeStore } from "@/ui/hooks/useUiRange";

describe("顶栏时间范围的禁用", () => {
  it("页面声明原因时顶栏禁用，离开后恢复；禁用不改动用户选的范围", () => {
    const before = uiRangeStore.getSnapshot();
    rangeLockStore.getState().lock("总览的各块用自己的时间窗");
    expect(rangeLockStore.getState().reason).toBe("总览的各块用自己的时间窗");
    rangeLockStore.getState().unlock("总览的各块用自己的时间窗");
    expect(rangeLockStore.getState().reason).toBeNull();
    expect(uiRangeStore.getSnapshot()).toBe(before);
  });
  it("别的页先声明了新的原因时，旧页的解除不把它清掉", () => {
    rangeLockStore.getState().lock("新页");
    rangeLockStore.getState().unlock("旧页");
    expect(rangeLockStore.getState().reason).toBe("新页");
    rangeLockStore.getState().unlock("新页");
  });
});
