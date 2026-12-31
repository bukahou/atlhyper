import { describe, expect, it } from "vitest";
import { currentNav, listsEveryEnv, NAV, needsCluster, needsTelemetry } from "./nav";

describe("currentNav", () => {
  it("总览只认本页；子页面算在上一级下面，前缀相同的别的页不算", () => {
    expect(currentNav("/")).toBe("home");
    expect(currentNav("/services/shop/checkout")).toBe("services");
    expect(currentNav("/servicesx")).toBeNull();
  });
  it("几项都算时取写得最细的：依赖图不亮成「服务」，容量、K8s 资源不亮成「节点与机器」", () => {
    expect(currentNav("/services/map")).toBe("map");
    expect(currentNav("/services/conformance")).toBe("services");
    expect(currentNav("/infra/capacity")).toBe("capacity");
    expect(currentNav("/infra/resources/cronjob")).toBe("workloads");
    expect(currentNav("/infra/nodes/node-1")).toBe("infra");
    expect(currentNav("/middleware/redis/shop/cache")).toBe("middleware");
  });
});

describe("NAV", () => {
  it("分三组：先看的、应用、机器；依赖图单独一项，在应用里第一个", () => {
    expect(NAV.map((g) => `${g.key}:${g.items.map((n) => n.key).join(",")}`)).toEqual(["home,incidents,changes", "map,services,middleware,traces,logs,errors,slo,aiApps", "infra,workloads,capacity"].map((x, i) => `${["", "apps", "machines"][i]}:${x}`));
  });
});

describe("listsEveryEnv", () => {
  it("事件、总览、变更一直列全部环境；别的不是", () => {
    for (const path of ["/", "/incidents", "/incidents/abc", "/changes"]) expect(listsEveryEnv(path), path).toBe(true);
    for (const path of ["/services", "/infra", "/ask"]) expect(listsEveryEnv(path), path).toBe(false);
  });
});

describe("needsCluster", () => {
  it("一个集群都没登记、没上报时：设置的每一页、我的账号照样打得开；按集群取数的页整页写还没有", () => {
    for (const path of ["/settings", "/settings/members", "/settings/notify", "/settings/clusters", "/settings/ai", "/settings/audit", "/settings/about", "/account", "/incidents/abc", "/ask/3"]) expect(needsCluster(path), path).toBe(false);
    for (const path of ["/", "/incidents", "/ask", "/services", "/changes", "/infra", "/accounts"]) expect(needsCluster(path), path).toBe(true);
  });
});

describe("needsTelemetry", () => {
  it("整页靠遥测的页与它们的子页；总览、事件、变更、基础设施、提问、设置不算", () => {
    for (const path of ["/services", "/services/map", "/services/shop/checkout", "/errors", "/errors/abc", "/ai-apps", "/logs", "/traces", "/traces/abc", "/slo"]) expect(needsTelemetry(path), path).toBe(true);
    for (const path of ["/", "/incidents", "/incidents/abc", "/changes", "/infra", "/infra/capacity", "/infra/nodes/node-1", "/ask", "/settings/ai", "/servicesx"]) expect(needsTelemetry(path), path).toBe(false);
  });
});
