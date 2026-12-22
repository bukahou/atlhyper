import { describe, expect, it } from "vitest";
import { servicesZh } from "@/i18n/locales/ui-services-zh";
import { distinguishText } from "./distinguish";

describe("distinguishText", () => {
  it("按后端给的码标环境、命名空间或两样；名字唯一时不标", () => {
    expect(distinguishText({ distinguishBy: "environment", namespace: "shop", environment: "prod" }, servicesZh)).toBe("prod");
    expect(distinguishText({ distinguishBy: "environment", namespace: "shop", environment: "" }, servicesZh)).toBe("未标环境");
    expect(distinguishText({ distinguishBy: "namespace", namespace: "shop-b", environment: "" }, servicesZh)).toBe("shop-b");
    expect(distinguishText({ distinguishBy: "both", namespace: "shop", environment: "dev" }, servicesZh)).toBe("shop · dev");
    expect(distinguishText({ distinguishBy: "", namespace: "shop", environment: "prod" }, servicesZh)).toBe("");
  });
});
