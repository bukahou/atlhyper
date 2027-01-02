import { describe, expect, it } from "vitest";
import { newUsualEn, newUsualJa, newUsualZh } from "@/i18n/locales/new-usual";
import { worseEn, worseJa, worseZh } from "@/i18n/locales/worse-than-usual";
import type { IncidentNewUsual } from "@/types/incident-view";
import { levelText, newUsualText, worseText } from "./worse-than-usual";

const usual = { unit: "ms" as const, now: 480, sameTime: 240, days: 7, earlier: 231, since: "2026-12-20T02:05:00Z" };
const item = { entityKey: "shop/service/checkout", metric: "sustained_latency" as const, usual, endReason: "" as const };
const base: IncidentNewUsual = { status: "available", action: "", since: null, items: [item], availableAt: null, blockers: [], acceptedBy: "", acceptedAt: null, until: null, undoneBy: "", endedAt: null };
const units = { ms: "{n} ms", s: "{n} s" };
const x = { time: (iso: string) => iso.slice(5, 16), levels: levelText(usual, worseZh, units), names: "Pod 没就绪", lasting: "25 小时" };

describe("就当新的平时一栏的那一句", () => {
  it("每种状态各一句，三种语言都没有剩下的占位", () => {
    const accepted = { ...base, status: "accepted" as const, acceptedBy: "alice", acceptedAt: "2026-12-21T03:00:00Z", until: "2026-12-28T03:00:00Z" };
    const ended = { ...accepted, status: "ended" as const, until: null, endedAt: "2026-12-22T05:00:00Z" };
    const cases: [IncidentNewUsual, string][] = [
      [{ ...base, status: "waiting", availableAt: "2026-12-21T02:05:00Z" }, "12-21T02:05 还没回到原来的水平时，可以就当新的平时"],
      [base, "已经 25 小时 没回到原来的水平：P95 480 ms"],
      [{ ...base, status: "blocked", blockers: ["not_ready"] }, "一直没回到原来的水平，但这起事件里还有别的问题没好（Pod 没就绪），现在不能就当新的平时"],
      [accepted, "alice 在 12-21T03:00 把这个水平就当新的平时：P95 480 ms。比它还差很多时会再报；12-28T03:00 之后自己失效"],
      [{ ...ended, items: [{ ...item, endReason: "returned" }] }, "alice 在 12-21T03:00 把这个水平就当过新的平时：P95 480 ms。12-22T05:00 回到了原来的水平，已经不算数"],
      [{ ...ended, undoneBy: "bob", items: [{ ...item, endReason: "undone" }] }, "alice 在 12-21T03:00 把这个水平就当过新的平时：P95 480 ms。bob 在 12-22T05:00 撤回了"],
      [{ ...ended, acceptedBy: "", items: [{ ...item, endReason: "expired" }] }, "有人 在 12-21T03:00 把这个水平就当过新的平时：P95 480 ms。12-22T05:00 满 7 天，已经自己失效"],
    ];
    for (const [v, want] of cases) {
      expect(newUsualText(v, newUsualZh, x)).toBe(want);
      for (const copy of [newUsualJa, newUsualEn]) expect(newUsualText(v, copy, x)).not.toMatch(/[{}]/);
    }
  });

  it("比认下的还差很多：平时说的是人认下的水平", () => {
    const again = { ...usual, now: 960, accepted: 480 };
    expect(worseText(again, worseZh, units, "12-23 10:00")).toBe("P95 960 ms；平时：人认下的 480 ms；从 12-23 10:00 起一直没好");
    for (const copy of [worseJa, worseEn]) expect(worseText(again, copy, units, "x")).toContain("480");
  });
});
