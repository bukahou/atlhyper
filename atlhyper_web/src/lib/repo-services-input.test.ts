import { describe, expect, it } from "vitest";
import { isServiceRefText, repoServicesProblem, serviceRefsFromTexts, serviceRefText } from "./repo-services-input";

describe("仓库对应的服务", () => {
  it("命名空间/名称 都要是 DNS-1123 标签", () => {
    expect(isServiceRefText("shop/checkout")).toBe(true);
    expect(isServiceRefText("shop/Checkout")).toBe(false);
    expect(isServiceRefText("checkout")).toBe(false);
    expect(isServiceRefText("shop/-x")).toBe(false);
    expect(isServiceRefText("a/b/c")).toBe(false);
  });
  it("转请求体时去重、保序；能转回文本", () => {
    const refs = serviceRefsFromTexts(["shop/a", "data/db", "shop/a"]);
    expect(refs).toEqual([{ namespace: "shop", name: "a" }, { namespace: "data", name: "db" }]);
    expect(refs.map(serviceRefText)).toEqual(["shop/a", "data/db"]);
  });
  it("超过 50 个或有不合规的报问题", () => {
    expect(repoServicesProblem(["shop/a"])).toBeNull();
    expect(repoServicesProblem(["shop/A"])).toBe("invalid");
    expect(repoServicesProblem(Array.from({ length: 51 }, (_, i) => `ns/s${i}`))).toBe("tooMany");
  });
});
