import { describe, expect, it } from "vitest";
import { adminKeys, apmKeys, clusterKeys, logsKeys, metricsKeys, observeKeys, sloKeys } from "./keys";

describe("clusterKeys", () => {
  it("不同集群的键不同：切换集群即切换缓存", () => {
    expect(clusterKeys.events("c1")).not.toEqual(clusterKeys.events("c2"));
    expect(clusterKeys.resourceList("pod", "c1")).not.toEqual(clusterKeys.resourceList("pod", "c2"));
  });

  it("键的形状固定为 [域, 资源, 范围]", () => {
    expect(clusterKeys.events("c1")).toEqual(["cluster", "events", { clusterId: "c1" }]);
    expect(clusterKeys.resourceList("pod", "c1")).toEqual(["cluster", "pod-list", { clusterId: "c1" }]);
    expect(clusterKeys.resourceDetail("pod", "c1", { namespace: "ns1", name: "web-1" })).toEqual([
      "cluster",
      "pod-detail",
      { clusterId: "c1", namespace: "ns1", name: "web-1" },
    ]);
  });

  it("详情的键带 namespace 与 name：连续点不同行时各用各的缓存", () => {
    const first = clusterKeys.resourceDetail("pod", "c1", { namespace: "ns1", name: "web-1" });
    expect(first).not.toEqual(clusterKeys.resourceDetail("pod", "c1", { namespace: "ns1", name: "web-2" }));
    expect(first).not.toEqual(clusterKeys.resourceDetail("pod", "c1", { namespace: "ns2", name: "web-1" }));
  });

  it("集群级资源没有 namespace，键里记为空串", () => {
    expect(clusterKeys.resourceDetail("node", "c1", { name: "node-1" })).toEqual([
      "cluster",
      "node-detail",
      { clusterId: "c1", namespace: "", name: "node-1" },
    ]);
  });

  it("写操作的失效范围是该类资源全部集群的列表与详情（键的前缀）", () => {
    expect(clusterKeys.resourceScope("pod")).toEqual([
      ["cluster", "pod-list"],
      ["cluster", "pod-detail"],
    ]);
    expect(clusterKeys.resourceList("pod", "c1").slice(0, 2)).toEqual(clusterKeys.resourceLists("pod"));
    expect(clusterKeys.resourceDetail("pod", "c1", { name: "web-1" }).slice(0, 2)).toEqual(
      clusterKeys.resourceDetails("pod"),
    );
  });

  it("日志的键带容器、行数与哪一次运行：换一样就是另一份数据", () => {
    const stream = { namespace: "ns1", podName: "web-1", containerName: "app", tailLines: 100, previous: false };
    expect(clusterKeys.podLogs("c1", stream)).toEqual([
      "cluster",
      "pod-logs",
      { clusterId: "c1", namespace: "ns1", name: "web-1", container: "app", tailLines: 100, previous: false },
    ]);
    expect(clusterKeys.podLogs("c1", stream)).not.toEqual(clusterKeys.podLogs("c1", { ...stream, previous: true }));
    expect(clusterKeys.podLogs("c1", stream)).not.toEqual(
      clusterKeys.podLogs("c1", { ...stream, tailLines: 200 }),
    );
  });

  it("某个资源自己的事件按 kind / namespace / name 区分", () => {
    expect(clusterKeys.resourceEvents("c1", { kind: "Pod", namespace: "ns1", name: "web-1" })).toEqual([
      "cluster",
      "resource-events",
      { clusterId: "c1", kind: "Pod", namespace: "ns1", name: "web-1" },
    ]);
  });
});

describe("adminKeys", () => {
  it("权限表不属于任何集群", () => {
    expect(adminKeys.permissionTable()).toEqual(["admin", "permission-table"]);
  });

  it("入口路径按集群分缓存：切换集群不串", () => {
    expect(adminKeys.entryPath("c1")).toEqual(["admin", "entry-path", { clusterId: "c1" }]);
    expect(adminKeys.entryPath("c1")).not.toEqual(adminKeys.entryPath("c2"));
  });
});

describe("观测信号的键", () => {
  it("每个信号一个域，域的前缀能覆盖该信号的全部查询（手动刷新与写操作后的失效用）", () => {
    expect(metricsKeys.snapshot("c1").slice(0, 1)).toEqual(metricsKeys.all);
    expect(metricsKeys.nodeHistory("c1", "node-1", { hours: 1 }).slice(0, 1)).toEqual(metricsKeys.all);
    expect(logsKeys.histogram("c1", { since: "1h" }).slice(0, 1)).toEqual(logsKeys.all);
    expect(apmKeys.traceDetail("c1", "t1").slice(0, 1)).toEqual(apmKeys.all);
    expect(sloKeys.domainsForRange("c1", { since: "1h" }).slice(0, 1)).toEqual(sloKeys.all);
  });

  it("键的形状与集群资源一致：[域, 资源, { clusterId, ...参数 }]", () => {
    expect(apmKeys.services("c1", { since: "1h" })).toEqual(["apm", "services", { clusterId: "c1", since: "1h" }]);
    expect(sloKeys.domainHistory("c1", "a.example.com", "6h")).toEqual(["slo", "domain-history", { clusterId: "c1", host: "a.example.com", window: "6h" }]);
  });

  it("信号新鲜度不属于某一个信号：四个观测页共用一份", () => {
    expect(observeKeys.signalFreshness("c1")).toEqual(["observe", "signal-freshness", { clusterId: "c1" }]);
  });
});
