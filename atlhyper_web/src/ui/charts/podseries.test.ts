import { describe, expect, it } from "vitest";
import type { PodSeriesView } from "@/api/pod-series";
import { podSeriesHeadline, podSeriesLine, type PodSeriesTexts } from "./podseries";

const texts: PodSeriesTexts = {
  sub: "最高的 Pod · 平均 {avg}",
  subStale: "最高的 Pod · 数据停在 {time}",
  noLimit: "没设上限",
  podStale: "数据停在 {time}",
  limitShare: "占上限 {pct}%",
};
const format = (v: number) => `${v}B`;
const clock = (iso: string) => iso.slice(11, 16);

function view(over: Partial<PodSeriesView> = {}): PodSeriesView {
  return {
    metric: "memory",
    unit: "bytes",
    limit: 1000,
    request: 500,
    stepSeconds: 30,
    points: [
      { at: "2026-12-09T08:00:00Z", value: 300, max: 400, limitRatio: 30, maxLimitRatio: 40, pods: 2 },
      { at: "2026-12-09T08:00:30Z", value: 350, max: 450, limitRatio: 35, maxLimitRatio: 45, pods: 2 },
    ],
    freshness: { lastAt: "2026-12-09T08:00:40Z", stale: false },
    throttling: null,
    ...over,
  };
}

describe("podSeriesHeadline", () => {
  it("工作负载：右上角是最后一格最高的 Pod，标题下写最后一格的平均", () => {
    expect(podSeriesHeadline(view(), "workload", texts, format, clock)).toEqual({ sub: "最高的 Pod · 平均 350B", value: "450B" });
  });

  it("单个 Pod：右上角是它最后一格的值，标题下写后端算好的占上限比例", () => {
    expect(podSeriesHeadline(view(), "pod", texts, format, clock)).toEqual({ sub: "占上限 35%", value: "350B" });
  });

  it("单个 Pod 没设上限：不写比例，写没设上限", () => {
    const v = view({ limit: null, points: [{ at: "2026-12-09T08:00:00Z", value: 300, max: 300, limitRatio: null, maxLimitRatio: null, pods: 1 }] });
    expect(podSeriesHeadline(v, "pod", texts, format, clock)).toEqual({ sub: "没设上限", value: "300B" });
  });

  it("后端判数据停了：写停在几点（按后端给的最后一点），不写最后一格的平均或比例", () => {
    const v = view({ freshness: { lastAt: "2026-12-09T07:10:00Z", stale: true } });
    expect(podSeriesHeadline(v, "pod", texts, format, clock).sub).toBe("数据停在 07:10");
    expect(podSeriesHeadline(v, "workload", texts, format, clock).sub).toBe("最高的 Pod · 数据停在 07:10");
  });

  it("没有数据：标题下与右上角都空着（图里由空状态说明）", () => {
    const v = view({ points: [], freshness: { lastAt: null, stale: true } });
    expect(podSeriesHeadline(v, "pod", texts, format, clock)).toEqual({ sub: "", value: undefined });
    expect(podSeriesHeadline(undefined, "pod", texts, format, clock)).toEqual({ sub: "", value: undefined });
  });
});

describe("podSeriesLine", () => {
  it("工作负载画最高的 Pod，单个 Pod 画它自己的值", () => {
    expect(podSeriesLine(view(), "workload")).toEqual([
      { t: Date.parse("2026-12-09T08:00:00Z"), v: 400 },
      { t: Date.parse("2026-12-09T08:00:30Z"), v: 450 },
    ]);
    expect(podSeriesLine(view(), "pod").map((p) => p.v)).toEqual([300, 350]);
  });
});
