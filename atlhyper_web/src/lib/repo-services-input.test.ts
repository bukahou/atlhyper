import { describe, expect, it } from "vitest";
import { hasRow, isServiceRefText, repoServicesProblem, rowsFromRefs, serviceRefsFromRows, serviceRefText } from "./repo-services-input";

describe("仓库对应的服务", () => {
  it("命名空间/名称 都要是 DNS-1123 标签", () => {
    expect(isServiceRefText("shop/checkout")).toBe(true);
    expect(isServiceRefText("shop/Checkout")).toBe(false);
    expect(isServiceRefText("checkout")).toBe(false);
    expect(isServiceRefText("shop/-x")).toBe(false);
    expect(isServiceRefText("a/b/c")).toBe(false);
  });
  it("转请求体时去重、保序；能转回文本", () => {
    const refs = serviceRefsFromRows([{ text: "shop/a", env: null }, { text: "data/db", env: null }, { text: "shop/a", env: null }]);
    expect(refs).toEqual([{ namespace: "shop", name: "a" }, { namespace: "data", name: "db" }]);
    expect(refs.map(serviceRefText)).toEqual(["shop/a", "data/db"]);
  });
  it("已登记的带环境的读进来再保存，环境原样带上（不带的仍不带 = 各环境都算）", () => {
    const refs = [{ namespace: "shop", name: "a" }, { namespace: "shop", name: "b", environment: "prod" }, { namespace: "shop", name: "b", environment: "" }];
    const rows = rowsFromRefs(refs);
    expect(rows).toEqual([{ text: "shop/a", env: null }, { text: "shop/b", env: "prod" }, { text: "shop/b", env: "" }]);
    expect(serviceRefsFromRows(rows)).toEqual(refs);
  });
  it("同一个服务按不同环境是不同的几项；同一个环境算重复", () => {
    const rows = [{ text: "shop/b", env: "prod" }];
    expect(hasRow(rows, { text: "shop/b", env: "prod" })).toBe(true);
    expect(hasRow(rows, { text: "shop/b", env: null })).toBe(false);
    expect(hasRow(rows, { text: "shop/b", env: "" })).toBe(false);
  });
  it("超过 50 个或有不合规的报问题", () => {
    expect(repoServicesProblem([{ text: "shop/a", env: null }])).toBeNull();
    expect(repoServicesProblem([{ text: "shop/A", env: null }])).toBe("invalid");
    expect(repoServicesProblem(Array.from({ length: 51 }, (_, i) => ({ text: `ns/s${i}`, env: null })))).toBe("tooMany");
  });
});
