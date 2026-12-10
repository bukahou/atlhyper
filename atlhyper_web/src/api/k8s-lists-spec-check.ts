/**
 * 编译期核对：规格生成的资源清单类型能当手写类型用（后端改了字段而这边没跟上时类型检查不过）。只有类型，不进打包。
 */
import type { components } from "@/types/api.gen";
import type { ClusterInfo, IngressItem, NamespaceItem } from "@/types/cluster";
import type { PVItem } from "./pv";
import type { PVCItem } from "./pvc";
import type { NetworkPolicyItem } from "./network-policy";
import type { ResourceQuotaItem } from "./resource-quota";
import type { LimitRangeItem } from "./limit-range";
import type { ServiceAccountItem } from "./service-account";

type S = components["schemas"];

export const ingressFromSpec = (x: S["K8sIngressItem"]): IngressItem => x;
export const pvFromSpec = (x: S["K8sPVItem"]): PVItem => x;
export const pvcFromSpec = (x: S["K8sPVCItem"]): PVCItem => x;
export const networkPolicyFromSpec = (x: S["K8sNetworkPolicyItem"]): NetworkPolicyItem => x;
export const resourceQuotaFromSpec = (x: S["K8sResourceQuotaItem"]): ResourceQuotaItem => x;
export const limitRangeFromSpec = (x: S["K8sLimitRangeItem"]): LimitRangeItem => x;
export const serviceAccountFromSpec = (x: S["K8sServiceAccountItem"]): ServiceAccountItem => x;
export const namespaceFromSpec = (x: S["K8sNamespaceItem"]): NamespaceItem => x;
export const clusterFromSpec = (x: S["AgentClusterInfo"]): ClusterInfo => x;
