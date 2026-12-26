import { describe, expect, it } from "vitest";
import { incidentsZh } from "./ui-incidents-zh";
import { incidentsJa } from "./ui-incidents-ja";
import { incidentListZh } from "./ui-incident-list-zh";
import { incidentListJa } from "./ui-incident-list-ja";
import { zhIncidentDetail as incidentDetailZh } from "./incident-zh";
import { jaIncidentDetail as incidentDetailJa } from "./incident-ja";

describe("事件列表的筛选与时长说法", () => {
  it("「已恢复」那个筛选叫「已结束」（含失联关闭的，含义与数不变）", () => {
    expect(incidentListZh.filters.resolved).toBe("已结束");
    expect(incidentListJa.filters.resolved).toBe("終了済み");
  });
  it("失联关闭的时长写不知道何时结束（中日文都有）", () => {
    expect(incidentsZh.table.endUnknown).toBe("不知道何时结束");
    expect(incidentsJa.table.endUnknown).not.toBe("");
    expect(incidentDetailZh.endUnknown).toContain("不知道何时结束");
    expect(incidentDetailJa.endUnknown).not.toBe("");
  });
});
