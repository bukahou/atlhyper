import { describe, expect, it } from "vitest";
import type { ServiceMapView } from "@/api/observe-services";
import { mapNodeTone } from "./map-tone";

type Node = ServiceMapView["nodes"][number];
const node = (tone: string, incidentId = "") => ({ incidentId, status: { tone } }) as Pick<Node, "incidentId" | "status">;

describe("mapNodeTone", () => {
  it("有没好的事件的是红的，状态写着「注意」也一样；没有事件的照状态", () => {
    expect(mapNodeTone(node("warn", "inc-1"))).toBe("crit");
    expect(mapNodeTone(node("ok", "inc-1"))).toBe("crit");
    expect(mapNodeTone(node("warn"))).toBe("warn");
    expect(mapNodeTone(node("crit"))).toBe("crit");
    expect(mapNodeTone(node("ok"))).toBe("");
  });
});
