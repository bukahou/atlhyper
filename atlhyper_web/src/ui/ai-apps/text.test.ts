import { describe, expect, it } from "vitest";
import { fullUseLabel } from "./text";

describe("fullUseLabel", () => {
  it("同一个服务同一种用途、一条没报环境一条报了 dev：图例上分得开", () => {
    const old = fullUseLabel({ key: "analysis", service: "shop-agent", environment: "" }, "深度分析", "其它");
    const now = fullUseLabel({ key: "analysis", service: "shop-agent", environment: "dev" }, "深度分析", "其它");
    expect(old).toBe("shop-agent · 深度分析");
    expect(now).toBe("shop-agent · dev · 深度分析");
    expect(old).not.toBe(now);
  });
  it("其余合成一项的照旧", () => {
    expect(fullUseLabel({ key: "_other", service: "", environment: "" }, "", "其它")).toBe("其它");
  });
});
