import { describe, expect, it } from "vitest";
import { infraJa } from "@/i18n/locales/ui-infra-ja";
import { infraZh } from "@/i18n/locales/ui-infra-zh";
import type { ResourceGroupGap } from "@/api/resources";
import { fill } from "@/lib/format/template";
import { tabGapNote } from "./tab-gaps";

const s = infraZh.tabGaps;
const label = (kind: string) => `<${kind}>`;
const time = (iso: string) => `T(${iso})`;
const at = "2026-01-02T03:04:05Z";
const gap = (kind: ResourceGroupGap["kind"], state: "reused" | "not_collected", lastSuccessAt: string | null = at): ResourceGroupGap => ({
  kind,
  collection: { state, lastSuccessAt, reason: null },
});

describe("页签合计旁的「数不全」（哪几类由后端给，前端不遍历各类去算）", () => {
  it("都是这一轮采到的：不标（阳性对照）", () => {
    expect(tabGapNote([], s, label, time)).toBeNull();
  });

  it("没采到的说按 0 算，沿用的说用的是哪一次的数，按后端给的顺序", () => {
    const note = tabGapNote([gap("deployment", "reused"), gap("job", "not_collected")], s, label, time);
    expect(note).toBe(
      fill(s.title, { kinds: [fill(s.reused, { kind: "<deployment>", time: `T(${at})` }), fill(s.missing, { kind: "<job>" })].join(s.separator) }),
    );
  });

  it("沿用但不知道是哪一次", () => {
    expect(tabGapNote([gap("hpa", "reused", null)], s, label, time)).toBe(fill(s.title, { kinds: fill(s.reusedUnknown, { kind: "<hpa>" }) }));
  });

  it("中日文都有这几句", () => {
    for (const k of ["mark", "title", "missing", "reused", "reusedUnknown", "separator"] as const) {
      expect(infraZh.tabGaps[k]).toBeTruthy();
      expect(infraJa.tabGaps[k]).toBeTruthy();
    }
  });
});
