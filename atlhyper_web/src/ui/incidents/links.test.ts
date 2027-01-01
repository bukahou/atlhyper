import { describe, expect, it } from "vitest";
import { paths } from "@/lib/paths";
import { memberHref } from "./links";

describe("memberHref", () => {
  it("入口带域名时到域名详情", () => {
    expect(memberHref("ingress", "shop", "web", "shop.example.com")).toBe(paths.slo("shop.example.com"));
  });
  it("入口没有域名（K8s Ingress 名）时到资源抽屉", () => {
    expect(memberHref("ingress", "shop", "web-ingress")).toBe(paths.resources("ingress", { namespace: "shop", name: "web-ingress" }));
  });
  it("运行时一行到服务详情的运行时页签", () => {
    expect(memberHref("runtime", "shop", "web")).toBe(paths.service("shop", "web", "runtime"));
  });
  it("外部一行到域名详情", () => {
    expect(memberHref("external", "", "shop.example.com", "shop.example.com")).toBe(paths.slo("shop.example.com"));
  });
  it("数据库、缓存到中间件里的那一套：名字写成「种类/名字」", () => {
    expect(memberHref("middleware", "shop", "redis/cache")).toBe("/middleware/redis/shop/cache");
    expect(memberHref("middleware", "shop", "cache")).toBeNull();
  });
  it("节点到节点页；不认识的类型没有页面", () => {
    expect(memberHref("node", "", "worker-1")).toBe(paths.node("worker-1"));
    expect(memberHref("logs", "shop", "x")).toBeNull();
  });
});
