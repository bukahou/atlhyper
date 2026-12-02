import { QueryClient } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

// 集群资源的列表工厂形状一致，用表驱动一次覆盖。
// vi.mock 会被提升到文件顶部，替身必须用 vi.hoisted 一起提升。
const datasource = vi.hoisted(() => {
  const readerNames = [
    "getPodOverview", "getPodDetail",
    "getNodeOverview", "getNodeDetail",
    "getDeploymentOverview", "getDeploymentDetail",
    "getServiceOverview", "getServiceDetail",
    "getNamespaceOverview", "getNamespaceDetail",
    "getIngressOverview", "getIngressDetail",
    "getStatefulSetList", "getStatefulSetDetail",
    "getDaemonSetList", "getDaemonSetDetail",
    "getJobList", "getJobDetail",
    "getCronJobList", "getCronJobDetail",
    "getPVList", "getPVDetail",
    "getPVCList", "getPVCDetail",
    "getNetworkPolicyList", "getNetworkPolicyDetail",
    "getResourceQuotaList", "getResourceQuotaDetail",
    "getLimitRangeList", "getLimitRangeDetail",
    "getServiceAccountList", "getServiceAccountDetail",
  ] as const;
  const readers = {} as Record<(typeof readerNames)[number], ReturnType<typeof vi.fn>>;
  for (const name of readerNames) readers[name] = vi.fn();
  return readers;
});
vi.mock("./cluster-fetch", () => datasource);

import { limitRangeListQuery, networkPolicyListQuery, resourceQuotaListQuery, serviceAccountListQuery } from "./cluster-policy";
import { pvcListQuery, pvListQuery } from "./cluster-storage";
import { cronJobListQuery, daemonSetListQuery, jobListQuery, statefulSetListQuery } from "./cluster-workload";
import { REFRESH } from "./refresh";

type ReaderName = keyof typeof datasource;

beforeEach(() => {
  for (const reader of Object.values(datasource)) reader.mockReset();
});
const listParams = { cluster_id: "c1" };

const LIST_CASES: { kind: string; factory: (clusterId: string) => object; reader: ReaderName; params: object }[] = [
  { kind: "statefulset", factory: statefulSetListQuery, reader: "getStatefulSetList", params: listParams },
  { kind: "daemonset", factory: daemonSetListQuery, reader: "getDaemonSetList", params: listParams },
  { kind: "job", factory: jobListQuery, reader: "getJobList", params: listParams },
  { kind: "cronjob", factory: cronJobListQuery, reader: "getCronJobList", params: listParams },
  { kind: "pv", factory: pvListQuery, reader: "getPVList", params: listParams },
  { kind: "pvc", factory: pvcListQuery, reader: "getPVCList", params: listParams },
  { kind: "netpol", factory: networkPolicyListQuery, reader: "getNetworkPolicyList", params: listParams },
  { kind: "quota", factory: resourceQuotaListQuery, reader: "getResourceQuotaList", params: listParams },
  { kind: "limit", factory: limitRangeListQuery, reader: "getLimitRangeList", params: listParams },
  { kind: "sa", factory: serviceAccountListQuery, reader: "getServiceAccountList", params: listParams },
];

// 表里的工厂返回类型各不相同，测试只关心它们共有的这几项
interface FactoryResult {
  queryKey: readonly unknown[];
  enabled?: boolean;
  refetchInterval?: unknown;
}
const asFactoryResult = (options: object) => options as FactoryResult;
const fetchWith = (options: object) => new QueryClient().fetchQuery(options as Parameters<QueryClient["fetchQuery"]>[0]);

describe.each(LIST_CASES)("$kind 列表", ({ kind, factory, reader, params }) => {
  it("没有选定集群时不启用", () => {
    expect(asFactoryResult(factory("")).enabled).toBe(false);
    expect(asFactoryResult(factory("c1")).enabled).toBe(true);
  });

  it("键里带 clusterId（不带旧的模块演示开关）", () => {
    expect(asFactoryResult(factory("c1")).queryKey).toEqual([
      "cluster",
      `${kind}-list`,
      { clusterId: "c1" },
    ]);
  });

  it("按集群取数，把取消信号交给数据源，返回解包后的数据", async () => {
    const unwrapped = { rows: [] };
    datasource[reader].mockResolvedValue(unwrapped);

    const result = await fetchWith(factory("c1"));

    expect(result).toBe(unwrapped);
    expect(datasource[reader]).toHaveBeenCalledTimes(1);
    const [calledParams, signal] = datasource[reader].mock.calls[0];
    expect(calledParams).toEqual(params);
    expect(signal).toBeInstanceOf(AbortSignal);
  });

  it("按默认档轮询", () => {
    expect(asFactoryResult(factory("c1")).refetchInterval).toBe(REFRESH.standard);
  });
});
