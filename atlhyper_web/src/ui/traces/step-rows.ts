/**
 * 一条链路的各步 → 画哪几行（纯函数）：同一种小调用收成一行，点开的列全、前面留一行可以收回去；
 * 只看最费时的那条路时，别的步先不画。
 */
import type { TraceFlow, TraceStep } from "@/types/model/apm";

type Run = TraceFlow["runs"][number];

/** 一行：单独的一步；收着的几步；点开之后可以收回去的那一行 */
export type StepRow = { kind: "step"; steps: [TraceStep] } | { kind: "run" | "runEnd"; run: Run; steps: TraceStep[] };

export function rowsOf(flow: TraceFlow, { openRuns, onlySlowPath }: { openRuns: ReadonlySet<string>; onlySlowPath: boolean }): { rows: StepRow[]; hidden: number } {
  const runs = new Map(flow.runs.map((r) => [r.first, r]));
  const rows: StepRow[] = [];
  let hidden = 0;
  for (let i = 0; i < flow.steps.length; ) {
    const run = runs.get(flow.steps[i].id);
    const steps = flow.steps.slice(i, i + (run?.count ?? 1));
    i += steps.length;
    if (onlySlowPath && !steps.some((s) => s.onSlowPath)) {
      hidden += steps.length;
      continue;
    }
    if (run && !openRuns.has(run.first)) {
      rows.push({ kind: "run", run, steps });
      continue;
    }
    if (run) rows.push({ kind: "runEnd", run, steps });
    rows.push(...steps.map((s): StepRow => ({ kind: "step", steps: [s] })));
  }
  return { rows, hidden };
}
