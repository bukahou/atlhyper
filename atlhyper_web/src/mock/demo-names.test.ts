import { describe, expect, it } from "vitest";
import * as aiSettings from "./ai-settings";
import { demoDataIn } from "./demo-names";
import * as notify from "./notify";

const CJK = /[　-ヿ㐀-䶿一-鿿＀-￯]/;

describe("演示数据的名字", () => {
  it("英文界面里没有中文、日文的名字", () => {
    const demo = [...Object.values(aiSettings), ...Object.values(notify)].filter((x) => typeof x === "object");
    expect(demo.length).toBeGreaterThan(5);
    expect(demo.map((x) => JSON.stringify(demoDataIn("en", x)).match(CJK)?.input?.slice(0, 80)).filter(Boolean)).toEqual([]);
  });

  it("中文、日文照原样；英文每次给同一个对象", () => {
    expect(demoDataIn("zh", notify.MOCK_CONDITIONS)).toBe(notify.MOCK_CONDITIONS);
    expect(demoDataIn("ja", notify.MOCK_CONDITIONS)).toBe(notify.MOCK_CONDITIONS);
    expect(demoDataIn("en", notify.MOCK_CONDITIONS)).toBe(demoDataIn("en", notify.MOCK_CONDITIONS));
  });
});
