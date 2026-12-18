import { describe, expect, it } from "vitest";
import { incidentsZh } from "./ui-incidents-zh";
import { incidentsJa } from "./ui-incidents-ja";

describe("事件列表的筛选与时长说法", () => {
  it("「已恢复」那个筛选叫「已结束」（含失联关闭的，含义与数不变）", () => {
    expect(incidentsZh.filters.recovered).toBe("已结束");
    expect(incidentsJa.filters.recovered).toBe("終了済み");
  });
});
