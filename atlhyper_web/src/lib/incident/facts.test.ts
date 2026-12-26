import { describe, expect, it } from "vitest";
import type { IncidentChain, IncidentDetail } from "@/api/aiops";
import { ownSpan } from "./facts";

const chain = (to: string | null) => ({ spread: { rows: [{ role: "source", from: "2026-12-01T12:25:00Z", to }] } }) as unknown as Pick<IncidentChain, "spread">;
const incident = (x: Partial<IncidentDetail>) => ({ startedAt: "2026-12-01T12:27:00Z", activeSeconds: 600, episodes: 1, state: "incident", clearing: null, ...x }) as IncidentDetail;

describe("真的坏着的起止", () => {
  it("还没好的不写好了：曲线暂时回到平时，事件还开着", () => {
    expect(ownSpan(incident({}), chain("2026-12-01T12:52:00Z"))).toEqual({ from: "2026-12-01T12:25:00Z", to: null });
  });

  it("在恢复、已经好了的用曲线上的起止", () => {
    const span = { from: "2026-12-01T12:25:00Z", to: "2026-12-01T12:52:00Z" };
    expect(ownSpan(incident({ clearing: { since: "2026-12-01T12:52:00Z", confirmAt: "2026-12-01T13:07:00Z", remainingSeconds: 300 } }), chain(span.to))).toEqual(span);
    expect(ownSpan(incident({ state: "stable" }), chain(span.to))).toEqual(span);
  });

  it("没有曲线的用事件记下的", () => {
    expect(ownSpan(incident({ state: "stable" }), undefined)).toEqual({ from: "2026-12-01T12:27:00Z", to: "2026-12-01T12:37:00.000Z" });
  });
});
