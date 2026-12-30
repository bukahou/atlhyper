import { describe, expect, it } from "vitest";
import type { TraceFlow, TraceStep } from "@/types/model/apm";
import { rowsOf } from "./step-rows";

const step = (id: string, onSlowPath = false): TraceStep => ({ id, callerId: "", depth: 1, kind: "database", service: 0, target: "mysql", mark: "DB", text: id, fullText: id, offsetMs: 0, durationMs: 1, calleeMs: null, failed: false, slowest: false, onSlowPath });
const flow: TraceFlow = {
  services: [], steps: [step("a", true), step("q1"), step("q2"), step("q3"), step("z", true)],
  runs: [{ first: "q1", count: 3, text: "select tag", elapsedMs: 3 }], others: { steps: 3, ms: 3 }, path: { columns: 0, nodes: [], links: [] },
};
const brief = (open: string[], onlySlowPath = false) => {
  const { rows, hidden } = rowsOf(flow, { openRuns: new Set(open), onlySlowPath });
  return `${rows.map((r) => `${r.kind}:${r.steps.map((s) => s.id).join("+")}`).join(" ")} / ${hidden}`;
};

describe("rowsOf", () => {
  it("同一种小调用收成一行；点开列全，前面留一行可以收回去", () => {
    expect(brief([])).toBe("step:a run:q1+q2+q3 step:z / 0");
    expect(brief(["q1"])).toBe("step:a runEnd:q1+q2+q3 step:q1 step:q2 step:q3 step:z / 0");
  });
  it("只看最费时的那条路：别的不画，数得出来", () => {
    expect(brief([], true)).toBe("step:a step:z / 3");
  });
});
