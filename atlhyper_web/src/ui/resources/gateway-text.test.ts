import { describe, expect, it } from "vitest";
import { resourcesZh } from "@/i18n/locales/ui-resources-zh";
import { gatewayListenerText, parentRef } from "./gateway-text";

describe("Gateway 的写法", () => {
  it("一个监听：协议 端口 · 允许的域名（没写域名是任意域名）", () => {
    expect(gatewayListenerText({ name: "https", port: 443, protocol: "HTTPS", hostname: "*.example.com", certificates: [], attachedRoutes: 2 }, resourcesZh)).toBe("HTTPS 443 · *.example.com");
    expect(gatewayListenerText({ name: "http", port: 80, protocol: "HTTP", hostname: "", certificates: [], attachedRoutes: 0 }, resourcesZh)).toBe("HTTP 80 · 任意域名");
  });
  it("HTTPRoute 挂在的 Gateway（namespace/name）→ 抽屉要的对象；写法不对时不给", () => {
    expect(parentRef("infra/edge")).toEqual({ namespace: "infra", name: "edge" });
    expect(parentRef("edge")).toBeNull();
  });
});
