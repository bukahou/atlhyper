import { describe, expect, it } from "vitest";
import { servicesZh } from "@/i18n/locales/ui-services-zh";
import { releaseVerdictText } from "./release-verdict";

const r = servicesZh.detail.releases;
const units = servicesZh.units;
const limits = { minutes: 15, requests: 30 };
type Compare = NonNullable<Parameters<typeof releaseVerdictText>[0]>;
type Metric = NonNullable<Compare["verdict"]>["metrics"][number];
const metric = (name: Metric["metric"], after: number, high: number, over: Partial<Metric> = {}): Metric => ({ metric: name, after, high, worse: false, already: false, blip: false, byChance: false, slight: false, daily: false, mix: false, ...over });
/** 判成什么；换完之后、换版那几分钟平常没有 */
const say = (status: NonNullable<Compare["verdict"]>["status"], metrics: Metric[] = [], more: Partial<Compare> = {}) => releaseVerdictText({ settled: null, switching: null, ...more, verdict: { status, metrics } }, limits, r, units);

describe("发布后变没变坏的那一句", () => {
  it("变坏：写出哪一项高过平时的上沿", () => {
    expect(say("worse", [metric("errorPct", 1, 3), metric("p99Ms", 900, 400, { worse: true })])).toEqual({ tone: "crit", text: "发布后变坏了：P99 900 毫秒，高过发布那时这个服务平时的上沿 400 毫秒" });
  });
  it("请求几乎没了：写每分钟从几个变成几个", () => {
    expect(say("worse", [metric("requests", 0.3, 20, { worse: true })])).toEqual({ tone: "crit", text: "发布后变坏了：每分钟的请求从 20 个变成 0.3 个" });
  });
  it("发布前就高过平时的：不说这次发布变坏，说之后没有更高，或回来了", () => {
    expect(say("already", [metric("errorPct", 0.1, 1), metric("p99Ms", 1100, 300, { already: true })])).toEqual({ tone: "", text: "发布前就已经高过平时了，之后没有明显更高，不是这次发布带来的：P99 1.1 秒，高过发布那时这个服务平时的上沿 300 毫秒" });
    expect(say("better", [metric("p99Ms", 90, 300, { already: true })])).toEqual({ tone: "ok", text: "发布前高过平时，发布后回到了这个服务平时的范围以内：P99。" });
  });
  it("没变坏、样本不够、判不了各一句；样本门槛照后端给的写", () => {
    expect(say("normal")?.tone).toBe("ok");
    expect(say("few_samples")?.text).toBe("发布后还不满 15 分钟或不到 30 个请求，样本不够，只给数不下结论。");
    expect(say("no_baseline")?.tone).toBe("");
    expect(releaseVerdictText(null, limits, r, units)).toBeNull();
    expect(releaseVerdictText({ verdict: null, settled: null, switching: null }, limits, r, units)).toBeNull();
  });
  it("没变坏：列出的几项放在句末（中文里拉丁字母与汉字不挤在一起）", () => {
    expect(say("normal", [metric("errorPct", 1, 3), metric("p99Ms", 1, 3)])?.text).toBe("发布后仍在这个服务平时的范围以内：错误率、P99。");
    expect(say("normal", [metric("p99Ms", 1, 3)])?.text).toBe("发布后仍在这个服务平时的范围以内：P99。");
  });
  it("没记下发布当时的平时范围（记这一项之前的发布）：只给数，说明为什么", () => {
    expect(say("not_recorded")).toEqual({ tone: "", text: "这次发布没有记下当时的平时范围，只给数不下结论。" });
  });
  it("只在换版那几分钟：写出过几个错，不算变坏；换完之后剩下的请求太少的写分不出", () => {
    const switching = { minutes: 4, requests: 80, failed: 12 };
    const settled = { from: "2026-12-26T06:32:00Z", to: "2026-12-26T06:58:00Z", partial: false, requests: 20, errorPct: 0, p50Ms: 20, p95Ms: 28, p99Ms: 29 };
    expect(say("blip", [metric("errorPct", 2, 1, { blip: true }), metric("p99Ms", 450, 200, { blip: true })], { switching })).toEqual({ tone: "ok", text: "换版那 4 分钟出过错：80 个请求失败了 12 个。换版那 4 分钟慢了一下。换完之后没有变差。" });
    expect(say("worse", [metric("errorPct", 2, 1, { blip: true }), metric("p99Ms", 450, 200, { worse: true })], { switching })?.text).toContain("换版那 4 分钟出过错：80 个请求失败了 12 个。");
    expect(say("few_samples", [], { switching, settled })?.text).toBe("看着变差了，但换完之后的请求不到 30 个，分不出是换版时的事还是新版的事，先不下结论。");
  });
  it("高过上沿、可是平时就会这样：写是每天这个时候都这样，还是慢的接口用得多了", () => {
    expect(say("normal", [metric("p99Ms", 210, 120, { daily: true })])).toEqual({ tone: "ok", text: "P99 210 毫秒，高过平时的上沿 120 毫秒，但前几天这个时候也都这样，不是这次发布带来的。" });
    expect(say("normal", [metric("errorPct", 0, 1), metric("p99Ms", 210, 120, { mix: true })])?.text).toBe("发布后仍在这个服务平时的范围以内：错误率。P99 210 毫秒，高过平时的上沿 120 毫秒，但只是慢的接口用得多了，每个接口都没有变慢。");
    expect(say("normal", [metric("errorPct", 3, 1, { mix: true })])?.text).toContain("每个接口都没有错得更多");
  });
  it("碰巧几个慢的：不说仍在平时的范围以内", () => {
    const chance = metric("p99Ms", 900, 200, { byChance: true });
    expect(say("normal", [metric("errorPct", 0, 1), chance])).toEqual({ tone: "ok", text: "发布后仍在这个服务平时的范围以内：错误率。P99 900 毫秒，高过平时的上沿 200 毫秒，但只是碰巧有几个慢的，不算变慢。" });
    expect(say("normal", [chance])?.text).toBe("P99 900 毫秒，高过平时的上沿 200 毫秒，但只是碰巧有几个慢的，不算变慢。");
    expect(say("normal", [metric("p99Ms", 1.39, 1.2, { slight: true })])?.text).toBe("P99 1 毫秒，比平时高一点，但比发布前只慢了几毫秒，感觉不到，不算变慢。");
    expect(say("normal", [metric("errorPct", 3.33, 1, { byChance: true })])?.text).toBe("错误率 3.33%，高过平时的上沿 1%，但只失败了一两个请求，不算错误变多。");
  });
});
