/**
 * 集群资源的读函数：调 api/ 并解包（读函数最后一个参数是可选的取消信号，原样交给 api 层）。
 * 只给 queries/ 里的查询工厂用；集群资源都是 0 级数据，访客也看真实数据，没有演示分支。
 */
import * as cronJobApi from "@/api/cronjob";
import * as deploymentApi from "@/api/deployment";
import * as eventApi from "@/api/event";
import * as ingressApi from "@/api/ingress";
import * as jobApi from "@/api/job";
import * as limitRangeApi from "@/api/limit-range";
import * as namespaceApi from "@/api/namespace";
import * as networkPolicyApi from "@/api/network-policy";
import * as podApi from "@/api/pod";
import * as pvApi from "@/api/pv";
import * as pvcApi from "@/api/pvc";
import * as resourceQuotaApi from "@/api/resource-quota";
import * as serviceAccountApi from "@/api/service-account";
import * as serviceApi from "@/api/service";
import * as workloadApi from "@/api/workload";

/** 列表查询：按集群取，namespace 可选（不传 = 全部 namespace） */
export interface NamespacedListParams {
  cluster_id: string;
  namespace?: string;
}

/** 详情查询：带 namespace 的资源里的某一个对象 */
export interface NamespacedResourceParams {
  ClusterID: string;
  Namespace: string;
  Name: string;
}

/**
 * Pod 日志文本（没有日志时为空串）。
 *
 * 没有演示数据：日志由 Agent 现场读取容器输出，经指令通道同步返回。
 */
export async function getPodLogs(
  params: { ClusterID: string; Namespace: string; Pod: string; Container?: string; TailLines?: number; Previous?: boolean },
  signal?: AbortSignal,
): Promise<podApi.PodLogsView> {
  const view = (await podApi.getPodLogs(params, signal)).data.data;
  if (!view) throw new Error("日志响应缺少 data");
  return view;
}

/** namespace 为空字符串时取全部命名空间 */
export async function getConfigMapList(params: { cluster_id: string; namespace: string }, signal?: AbortSignal) {
  return (await namespaceApi.getConfigMapList(params, signal)).data.data ?? [];
}

/** namespace 为空字符串时取全部命名空间 */
export async function getSecretList(params: { cluster_id: string; namespace: string }, signal?: AbortSignal) {
  return (await namespaceApi.getSecretList(params, signal)).data.data ?? [];
}

/** ConfigMap 的键值内容。没有演示数据：内容经指令通道由 Agent 现场读取 */
export function getConfigMapData(params: NamespacedResourceParams, signal?: AbortSignal) {
  return namespaceApi.getConfigMapData(params, signal);
}

/** Secret 的键值内容。没有演示数据：内容经指令通道由 Agent 现场读取 */
export function getSecretData(params: NamespacedResourceParams, signal?: AbortSignal) {
  return namespaceApi.getSecretData(params, signal);
}

// ============================================================
// Event
// ============================================================

/** 事件概览。返回解包后的数据；signal 用于取消请求 */
export async function getEventOverview(
  params: { ClusterID: string; Namespace?: string; Type?: string },
  signal?: AbortSignal,
) {
  return (await eventApi.getEventOverview(params, signal)).data.data;
}

/**
 * 某个资源自己的事件时间线（资源详情里的「事件」标签页用）。
 *
 * 没有演示数据：演示用的事件不按资源归档。
 */
export async function getEventsByResource(
  params: { cluster_id: string; kind: string; namespace?: string; name: string },
  signal?: AbortSignal,
) {
  return (await eventApi.getEventsByResource(params, signal)).data.events ?? [];
}

// ============================================================
// 写操作 —— 一律走真实接口（指令下发，没有演示数据）
// ============================================================

export { restartPod } from "@/api/pod";
export { cordonNode, uncordonNode } from "@/api/node";
export { scaleDeployment, restartDeployment, updateDeploymentImage } from "@/api/deployment";
export { restartWorkload } from "@/api/workload";

// ============================================================
// StatefulSet / DaemonSet
// ============================================================

export async function getStatefulSetList(params: NamespacedListParams, signal?: AbortSignal) {
  return (await workloadApi.getStatefulSetList(params, signal)).data.data ?? [];
}

export async function getDaemonSetList(params: NamespacedListParams, signal?: AbortSignal) {
  return (await workloadApi.getDaemonSetList(params, signal)).data.data ?? [];
}

// ============================================================
// Job / CronJob
// ============================================================

export async function getJobList(params: NamespacedListParams, signal?: AbortSignal) {
  return (await jobApi.getJobList(params, signal)).data.data ?? [];
}

export async function getCronJobList(params: NamespacedListParams, signal?: AbortSignal) {
  return (await cronJobApi.getCronJobList(params, signal)).data.data ?? [];
}

export async function getPVList(params: { cluster_id: string }, signal?: AbortSignal) {
  return (await pvApi.getPVList(params, signal)).data.data ?? [];
}

export async function getPVCList(params: { cluster_id: string; namespace?: string }, signal?: AbortSignal) {
  return (await pvcApi.getPVCList(params, signal)).data.data ?? [];
}

export async function getNetworkPolicyList(params: NamespacedListParams, signal?: AbortSignal) {
  return (await networkPolicyApi.getNetworkPolicyList(params, signal)).data.data ?? [];
}

export async function getResourceQuotaList(params: NamespacedListParams, signal?: AbortSignal) {
  return (await resourceQuotaApi.getResourceQuotaList(params, signal)).data.data ?? [];
}

export async function getLimitRangeList(params: NamespacedListParams, signal?: AbortSignal) {
  return (await limitRangeApi.getLimitRangeList(params, signal)).data.data ?? [];
}

export async function getServiceAccountList(params: NamespacedListParams, signal?: AbortSignal) {
  return (await serviceAccountApi.getServiceAccountList(params, signal)).data.data ?? [];
}

// 新界面资源清单用的平铺列表（旧界面用的是带卡片统计的概览接口）
export async function getDeploymentList(params: NamespacedListParams, signal?: AbortSignal) {
  return (await deploymentApi.getDeploymentList(params, signal)).data.data ?? [];
}

export async function getServiceList(params: NamespacedListParams, signal?: AbortSignal) {
  return (await serviceApi.getServiceList(params, signal)).data.data ?? [];
}

export async function getPodList(params: NamespacedListParams, signal?: AbortSignal) {
  return (await podApi.getPodList(params, signal)).data.data ?? [];
}

export async function getIngressList(params: NamespacedListParams, signal?: AbortSignal) {
  return (await ingressApi.getIngressList(params, signal)).data.data ?? [];
}

export async function getNamespaceList(params: { cluster_id: string }, signal?: AbortSignal) {
  return (await namespaceApi.getNamespaceList(params, signal)).data.data ?? [];
}
