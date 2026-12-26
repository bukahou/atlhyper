import { describe, expect, it } from "vitest";
import { logOrigin, logSource } from "./log-source";

const container = {
  serviceName: "",
  resource: { "k8s.namespace.name": "database", "k8s.pod.name": "store-0", "k8s.container.name": "store", "k8s.node.name": "node-1" },
};

describe("一条日志是谁打的", () => {
  it("应用自己发来的：写服务名", () => {
    expect(logSource({ serviceName: "checkout", resource: { "k8s.pod.name": "checkout-7d9f" } })).toBe("checkout");
  });
  it("从容器收来的没有服务名：写 Pod 名", () => {
    expect(logSource(container)).toBe("store-0");
  });
  it("两样都没有：空着", () => {
    expect(logSource({ serviceName: "", resource: {} })).toBe("");
  });
});

describe("展开后写它在哪", () => {
  it("命名空间、Pod、容器，按这个次序", () => {
    expect(logOrigin(container)).toEqual([["namespace", "database"], ["pod", "store-0"], ["container", "store"]]);
  });
  it("没有的那一项不列", () => {
    expect(logOrigin({ serviceName: "checkout", resource: { "k8s.namespace.name": "shop" } })).toEqual([["namespace", "shop"]]);
  });
  it("后端没给资源属性时一项都没有", () => {
    expect(logOrigin({ serviceName: "checkout", resource: undefined })).toEqual([]);
  });
});
