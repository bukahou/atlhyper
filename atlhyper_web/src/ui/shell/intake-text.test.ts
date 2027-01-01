import { describe, expect, it } from "vitest";
import type { TelemetryIntake } from "@/types/observe";
import { popsZh } from "@/i18n/locales/ui-pops-zh";
import { headlineView } from "./freshness-view";
import { intakeLines } from "./intake-text";

const now = new Date("2026-12-18T10:00:00");
const at = (hour: string) => new Date(`2026-12-18T${hour}:00`).toISOString();
const intake = (over: Partial<TelemetryIntake>): TelemetryIntake => ({ lost: [], refused: [], lostLastAt: null, refusedFrom: null, refusedTo: null, queuePct: 0, queueFilling: false, recent: false, ...over });

describe("最近一天有没有丢过数据（后端判好、给条数与时刻）", () => {
  it("丢了的说哪几种、多少条、最后一次；没收下的说从什么时候到什么时候、哪些会补上", () => {
    const lines = intakeLines(
      intake({
        lost: [{ signal: "traces", items: 12800, firstAt: at("02:00"), lastAt: at("03:10") }, { signal: "metrics", items: 900, firstAt: at("02:00"), lastAt: at("02:30") }],
        refused: [{ signal: "logs", items: 40, firstAt: at("01:00"), lastAt: at("01:20") }, { signal: "metrics", items: 7, firstAt: at("00:50"), lastAt: at("01:05") }],
        lostLastAt: at("03:10"), refusedFrom: at("00:50"), refusedTo: at("01:20"),
      }),
      now,
      popsZh,
    );
    expect(lines).toHaveLength(2);
    expect(lines[0]).toContain("链路 12,800 条、指标 900 条");
    expect(lines[0]).toContain("03:10");
    expect(lines[1]).toContain("日志、指标");
    expect(lines[1]).toContain("00:50");
    expect(lines[1]).toContain("01:20");
    expect(lines[1]).not.toContain("40"); // 重发几次数几次，条数说不准
  });

  it("写库跟不上时说排了多长；都没有、或旧版 Station 不带时一个字都不写", () => {
    expect(intakeLines(intake({ queuePct: 63.5, queueFilling: true }), now, popsZh)[0]).toContain("63.5%");
    expect(intakeLines(intake({ queuePct: 12 }), now, popsZh)).toEqual([]);
    expect(intakeLines(null, now, popsZh)).toEqual([]);
  });

  it("最近一小时里丢过、或写库跟不上：顶栏那个点变黄，仍说实时", () => {
    const data = (i: TelemetryIntake | null) => ({ headline: { status: "live" as const, at: at("09:59") }, signals: [], collectorHealthy: true, earliestAt: null, earliestReason: "" as const, clockBehindSeconds: null, intake: i });
    expect(headlineView(false, data(intake({ recent: true })))).toMatchObject({ kind: "live", warn: true });
    expect(headlineView(false, data(intake({ queueFilling: true })))).toMatchObject({ kind: "live", warn: true });
    expect(headlineView(false, data(intake({})))).toMatchObject({ kind: "live", warn: false });
    expect(headlineView(false, data(null))).toMatchObject({ kind: "live", warn: false });
  });
});
