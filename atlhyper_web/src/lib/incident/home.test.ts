import { describe, expect, it } from "vitest";
import type { IncidentChain } from "@/api/aiops";
import { homeZh } from "@/i18n/locales/ui-home-zh";
import { whatZh } from "@/i18n/locales/ui-what-zh";
import { homeSteps, splitAmount } from "./home";
import type { IncidentWhat } from "./what";

type Spread = IncidentChain["spread"];
const row = (name: string, role: string, from: string) => ({ name, role, from }) as Spread["rows"][number];
const texts = { copy: homeZh.now.steps, listSep: "、", at: (iso: string) => iso.slice(11, 16), sub: (r: Spread["rows"][number]) => `${r.name} 的数` };
const spread = (x: Partial<Spread>): Spread => ({ rows: [], more: 0, checked: [], unchecked: [], marks: [], ...x });

describe("homeSteps", () => {
  it("发布、源头、跟着坏的、没受影响的，最多四步", () => {
    const steps = homeSteps(
      spread({
        marks: [{ kind: "found", at: "2026-01-02T11:44:00Z", name: "" }, { kind: "release", at: "2026-01-02T11:40:00Z", name: "checkout" }],
        rows: [row("checkout", "source", "2026-01-02T11:42:00Z"), row("shop.example.com", "dragged", "2026-01-02T11:43:00Z"), row("web", "dragged", "2026-01-02T11:45:00Z")],
        more: 1,
        checked: [{ lane: "a", name: "orders" }],
      }),
      18,
      texts,
    );
    expect(steps.map((s) => [s.tone, s.when, s.title, s.sub])).toEqual([
      ["acc", "11:40", "发布了 checkout", ""],
      ["crit", "11:42 · 源头", "checkout 开始变坏", "checkout 的数"],
      ["warn", "11:43", "shop.example.com 等 3 处跟着坏", "shop.example.com 的数"],
      ["ok", "没受影响", "其余 18 个服务", "orders 查过，没问题"],
    ]);
  });
  it("没有发布、没有牵连、不知道几个正常：只有源头一步", () => {
    expect(homeSteps(spread({ rows: [row("checkout", "source", "2026-01-02T11:42:00Z")] }), null, texts)).toHaveLength(1);
  });
});

describe("splitAmount", () => {
  const what = { number: { unit: "percent", now: 40 } } as IncidentWhat;
  it("标题里的那个数单独拿出来标红", () => expect(splitAmount("checkout 有 40% 的请求在失败", what, whatZh)).toEqual(["checkout 有 ", "40%", " 的请求在失败"]));
  it("标题里没有数：整句照写", () => {
    expect(splitAmount("checkout 从外面打不开", null, whatZh)).toEqual(["checkout 从外面打不开", "", ""]);
    expect(splitAmount("checkout 变慢了", what, whatZh)[1]).toBe("");
  });
});
