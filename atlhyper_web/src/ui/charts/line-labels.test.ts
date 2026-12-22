import { describe, expect, it } from "vitest";
import { LABEL_GAP, placeLineLabels } from "./timechart";

const plot = { left: 46, right: 600, top: 8, bottom: 146 };
const apart = (r: ReturnType<typeof placeLineLabels>) => Math.abs(r.refLabelY! - r.bandLabelY!);

describe("目标线与平时范围的说明", () => {
  it("离得远：各写在自己的线上面", () => {
    expect(placeLineLabels(plot, 40, { top: 100, bottom: 130 })).toEqual({ refLabelY: 36, bandLabelY: 96 });
  });

  it("两条线挨着时错开，不叠在一起；哪条线在上都一样", () => {
    for (const refY of [90, 95, 99, 100, 101, 108, 115, 129, 131]) {
      const r = placeLineLabels(plot, refY, { top: 100, bottom: 130 });
      expect(apart(r), `目标线在 ${refY}`).toBeGreaterThanOrEqual(LABEL_GAP);
    }
  });

  it("都挤在图的最上面或最下面：仍不重叠，也不写到图外面", () => {
    for (const [refY, band] of [[8, { top: 8, bottom: 20 }], [10, { top: 12, bottom: 146 }], [146, { top: 140, bottom: 146 }], [120, { top: 118, bottom: 122 }]] as const) {
      const r = placeLineLabels(plot, refY, band);
      expect(apart(r)).toBeGreaterThanOrEqual(LABEL_GAP);
      for (const y of [r.refLabelY, r.bandLabelY]) {
        expect(y).toBeGreaterThanOrEqual(plot.top + 8);
        expect(y).toBeLessThanOrEqual(plot.bottom);
      }
    }
  });

  it("只有一条时写在它上面；太靠上就写到线下面", () => {
    expect(placeLineLabels(plot, 60, null).refLabelY).toBe(56);
    expect(placeLineLabels(plot, 10, null).refLabelY).toBeGreaterThan(10);
    expect(placeLineLabels(plot, null, { top: 60, bottom: 90 }).bandLabelY).toBe(56);
  });
});
