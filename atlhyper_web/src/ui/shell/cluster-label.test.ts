import { describe, expect, it } from "vitest";
import { clusterLabel } from "./cluster-label";

const list = [{ clusterId: "prod" }];

describe("侧栏的集群名", () => {
  it("在列表里：照列表", () => {
    expect(clusterLabel({ clusterId: "prod", list, failed: false })).toEqual({ kind: "current", clusterId: "prod" });
  });

  it("列表还没回来：上次选中的；没有就是加载中", () => {
    expect(clusterLabel({ clusterId: "prod", list: undefined, failed: false })).toEqual({ kind: "remembered", clusterId: "prod" });
    expect(clusterLabel({ clusterId: "", list: undefined, failed: false })).toEqual({ kind: "loading" });
  });

  it("列表没取到：不说没有集群 —— 记得上次选的就写它，不记得就写没取到", () => {
    expect(clusterLabel({ clusterId: "prod", list: undefined, failed: true })).toEqual({ kind: "remembered", clusterId: "prod" });
    expect(clusterLabel({ clusterId: "", list: undefined, failed: true })).toEqual({ kind: "unknown" });
  });

  it("服务端刚启动、集群还没报上来（列表是空的，但上次选过一个）：等它报上来，不说没有集群", () => {
    expect(clusterLabel({ clusterId: "prod", list: [], failed: false })).toEqual({ kind: "awaiting", clusterId: "prod" });
  });

  it("列表取到了、是空的、也没选过：还没有集群", () => {
    expect(clusterLabel({ clusterId: "", list: [], failed: false })).toEqual({ kind: "none" });
  });
});
