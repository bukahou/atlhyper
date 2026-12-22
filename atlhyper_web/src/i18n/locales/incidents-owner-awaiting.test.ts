import { describe, expect, it } from "vitest";
import { fill } from "@/ui/format/template";
import { incidentsZh } from "./ui-incidents-zh";
import { incidentsJa } from "./ui-incidents-ja";

describe("转交后等待接手的说法（后端给 owner.awaiting、时间线 accepted）", () => {
  it("处理人一栏：已指派给某人，等待接手", () => {
    expect(fill(incidentsZh.owner.awaiting, { name: "bob", time: "12-18 10:00" })).toBe("已指派给 bob（12-18 10:00 转交），等待接手");
    expect(fill(incidentsZh.owner.awaitingShort, { name: "bob" })).toBe("bob · 等待接手");
    expect(incidentsJa.owner.awaiting).toContain("{name}");
  });
  it("时间线：接手一条", () => {
    expect(fill(incidentsZh.owner.timeline.accepted, { actor: "bob" })).toBe("bob 接手了这起事件");
    expect(incidentsJa.owner.timeline.accepted).toContain("{actor}");
  });
});
