import { describe, expect, it } from "vitest";
import { en } from "@/i18n/locales/en";
import { ja } from "@/i18n/locales/ja";
import { zh } from "@/i18n/locales/zh";
import { releaseAfterText, releaseWorseText, type ReleaseAfter, type ReleaseOutcome } from "./after-text";

type Part = ReleaseAfter["parts"][number];
const part = (state: Part["state"], over: Partial<Part> = {}): Part => ({ state, kind: "", count: 1, names: [], more: 0, minutes: 0, failed: 0, ...over });
const after = (services: number, ...parts: Part[]): ReleaseAfter => ({ tone: "unknown", services, parts });
const say = (a: ReleaseAfter | null | undefined, t = zh) => releaseAfterText(a, t.ui.releaseAfter, t.ui.join);

describe("一条发布后面那一句", () => {
  it("一个服务：不写几个、不点名", () => {
    expect(say(after(1, part("fine")))).toBe("之后没有变差");
    expect(say(after(1, part("watching", { minutes: 6 })))).toBe("刚发布 6 分钟，还在看");
    expect(say(after(1, part("watching")))).toBe("刚发布，还在看");
    expect(say(after(1, part("still_worse", { kind: "slower", names: ["checkout"] })))).toBe("变慢了");
    expect(say(after(1, part("recovered", { kind: "slower", names: ["checkout"] })))).toBe("变慢过，已经好了");
    expect(say(after(1, part("replaced", { minutes: 8 })))).toBe("8 分钟后又发了一版，没来得及看出来");
    expect(say(after(1, part("still_worse", { kind: "errors", names: ["checkout"] }), part("still_worse", { kind: "slower", names: ["checkout"] })))).toBe("错误变多了，变慢了");
  });
  it("几个服务：写几个，变差的点名，太多时写头几个加等几个", () => {
    expect(say(after(12, part("fine", { count: 12 })))).toBe("12 个服务 · 之后没有变差");
    expect(say(after(12, part("still_worse", { kind: "slower", count: 2, names: ["cart", "web"] })))).toBe("12 个服务 · cart、web 变慢了");
    expect(say(after(12, part("still_worse", { kind: "slower", count: 6, names: ["a", "b", "c"], more: 3 })))).toBe("12 个服务 · a、b、c 等 6 个变慢了");
    expect(say(after(12, part("fine", { count: 9 }), part("few_samples", { count: 3 })))).toBe("12 个服务 · 9 个之后没有变差，3 个请求太少，看不出");
  });
  it("发布前就在变差的：不说这次发布变差了", () => {
    expect(say(after(1, part("already_worse", { kind: "slower", names: ["checkout"] })))).toBe("发布前就在变慢，之后没有更慢");
    expect(say(after(1, part("already_recovered", { kind: "errors", names: ["checkout"] })))).toBe("发布前就在出错，之后好了");
    expect(say(after(12, part("fine", { count: 11 }), part("already_worse", { kind: "slower", names: ["cart"] })))).toBe("12 个服务 · 11 个之后没有变差，cart 发布前就在变慢，之后没有更慢");
    expect(say(after(1, part("already_worse", { kind: "slower", names: ["checkout"] })), en)).toBe("already slow before the release, no worse since");
  });
  it("只在换版那几分钟：不说这次发布变差了；出过错的写失败了几个", () => {
    const failed = part("blip", { kind: "errors", names: ["cart"], failed: 12 });
    const slow = part("blip", { kind: "slower", count: 2 });
    expect(say(after(1, failed))).toBe("换版时出过错（失败 12 个请求），之后没有变差");
    expect(say(after(1, part("blip", { kind: "slower" })))).toBe("换版时慢了一下，之后没有变差");
    expect(say(after(4, failed, slow, part("fine")))).toBe("4 个服务 · cart 换版时出过错（失败 12 个请求），2 个换版时慢了一下，之后没有变差");
    expect(say(after(4, failed, slow, part("few_samples")))).toBe("4 个服务 · cart 换版时出过错（失败 12 个请求），2 个换版时慢了一下，之后没有变差，1 个请求太少，看不出");
    expect(say(after(2, part("still_worse", { kind: "slower", names: ["ledger"] }), failed))).toBe("2 个服务 · ledger 变慢了，cart 换版时出过错（失败 12 个请求），之后没有变差");
    expect(say(after(1, { ...failed, failed: 1 }), en)).toBe("1 request failed during the switchover, no worse since");
    expect(say(after(1, slow), ja)).toBe("入れ替え中に一時遅延，その後の悪化なし");
    expect(say(after(1, part("few_after_switch")))).toBe("换完之后的请求太少，看不出");
  });
  it("请求几乎没了：点名，排在前面；三种语言", () => {
    const gone = part("still_worse", { kind: "gone", names: ["cart"] });
    expect(say(after(1, gone))).toBe("发布后请求几乎没了");
    expect(say(after(5, gone, part("still_worse", { kind: "slower", names: ["web"] })))).toBe("5 个服务 · cart 发布后请求几乎没了，web 变慢了");
    expect(say(after(1, part("recovered", { kind: "gone", names: ["cart"] })))).toBe("请求几乎没了过，已经回来了");
    expect(say(after(1, gone), en)).toBe("almost no requests since the release");
    expect(say(after(1, gone), ja)).toBe("リリース後リクエストがほぼゼロ");
  });
  it("主控比页面新、多了不认识的情形：不写，不出错", () => {
    const unknown = "later" as Part["state"];
    expect(say(after(1, part(unknown, { kind: "slower", names: ["checkout"] })))).toBe("");
    expect(say(after(2, part(unknown), part("fine")))).toBe("2 个服务 · 1 个之后没有变差");
  });
  it("没有可说的不写", () => {
    expect(say(undefined)).toBe("");
    expect(say(null)).toBe("");
  });
  it("英文、日文", () => {
    const one = after(12, part("still_worse", { kind: "slower", count: 2, names: ["cart", "web"] }));
    expect(say(one, en)).toBe("12 services · cart, web: slower");
    expect(say(one, ja)).toBe("サービス 12 個 · cart、web が遅延");
  });
});

describe("服务清单行里那一句", () => {
  const now = new Date("2026-12-27T00:00:00Z");
  const outcome = (...worse: ReleaseOutcome["worse"]): ReleaseOutcome => ({ namespace: "shop", name: "checkout", environment: "", at: "2026-12-26T06:28:00Z", state: "still_worse", minutes: 0, worse, switching: null });
  const slower = { kind: "slower" as const, metric: "p95Ms" as const, before: 52, after: 193, usual: null, minutes: 30, settled: null };
  const row = (o: ReleaseOutcome | null, t = zh) => releaseWorseText(o, t.ui.releaseAfter, t.ui.services.units, t.ui.join, now).replace(/\d\d-\d\d \d\d:\d\d/, "HH:MM");
  it("什么时候、哪一项、从多少到多少", () => {
    expect(row(outcome(slower))).toBe("HH:MM 发布后变慢了：P95 52 毫秒 → 193 毫秒");
    expect(row(outcome({ kind: "errors", metric: "errorPct", before: 0, after: 8.129, usual: 1, minutes: 30, settled: null }, slower))).toBe("HH:MM 发布后错误变多了：错误率 0% → 8.13%；变慢了：P95 52 毫秒 → 193 毫秒");
    expect(row(outcome({ ...slower, metric: "p99Ms", before: null, after: 900, usual: 400 }))).toBe("HH:MM 发布后变慢了：P99 900 毫秒，平时最多 400 毫秒");
    expect(row(outcome(slower), en)).toBe("Since the HH:MM release: slower, P95 52 ms → 193 ms");
  });
  it("没有就不写", () => expect(row(null)).toBe(""));
});
