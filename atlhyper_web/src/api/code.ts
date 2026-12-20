/**
 * 代码改动：一个服务在一段时间前后带进来的提交（按发布前后镜像的提交号；没有提交号时按时间）。要 code.read。
 */
import type { components } from "@/types/api.gen";
import type { TimeRangeParams } from "@/lib/time-range";
import { windowParams } from "./errors";
import { del, get, put } from "./request";

export type CodeChanges = components["schemas"]["CodeChanges"];
export type CodeCommit = components["schemas"]["CodeCommit"];

export interface CodeChangesParams {
  /** 按服务问：命名空间 + 服务名（链路名或 K8s Service 名，后端按对应规则认） */
  namespace?: string;
  service?: string;
  /** 按服务问时服务的环境（后端给的，原样带上；不给 = 不分环境） */
  env?: string;
  /** 按工作负载问：实体键（变更时间线里发布的 entity.key）；给了时不用 namespace、service */
  workload?: string;
  /** RFC 3339 */
  from: string;
  to: string;
  /** 只看这段时间里的发布（变更时间线里看某一次发布带进来的提交） */
  releaseOnly?: boolean;
}

export async function getCodeChanges(clusterId: string, p: CodeChangesParams, signal?: AbortSignal): Promise<CodeChanges> {
  const who = p.workload ? { workload: p.workload } : { namespace: p.namespace ?? "", service: p.service ?? "", ...(p.env !== undefined ? { env: p.env } : {}) };
  return (await get<CodeChanges>("/api/v2/code/changes", { cluster_id: clusterId, ...who, from: p.from, to: p.to, ...(p.releaseOnly ? { release_only: "true" } : {}) }, signal)).data;
}

// ============================================================
// 代码来源：服务 → 仓库、线上提交、靠什么认出来的（设置 · 代码来源、服务详情）。读要 code.read，登记要 github.manage
// ============================================================

type Schemas = components["schemas"];
export type CodeSourceList = Schemas["CodeSourceList"];
export type ServiceCodeSource = Schemas["ServiceCodeSource"];
export type ServiceCodeSourceDetail = Schemas["ServiceCodeSourceDetail"];
export type CodeRegistrationRequest = Schemas["CodeRegistrationRequest"];
export type CodeRegistrationItem = CodeRegistrationRequest["items"][number];
export type CodeRegistrationResult = Schemas["CodeRegistrationResult"];

/**
 * 一个集群的服务的代码来源（缺来源的在前）
 * GET /api/v2/code/sources
 */
export async function getCodeSources(clusterId: string, signal?: AbortSignal): Promise<CodeSourceList> {
  return (await get<CodeSourceList>("/api/v2/code/sources", { cluster_id: clusterId }, signal)).data;
}

/**
 * 一个服务的代码来源（Pod、证据、版本历史）；env 空串 = 没报环境
 * GET /api/v2/code/sources/{namespace}/{name}
 */
export async function getCodeSource(clusterId: string, namespace: string, name: string, env: string, signal?: AbortSignal): Promise<ServiceCodeSourceDetail> {
  return (await get<ServiceCodeSourceDetail>(`/api/v2/code/sources/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`, { cluster_id: clusterId, env }, signal)).data;
}

/**
 * 一批登记（同一个服务与环境替换）
 * PUT /api/v2/code/registrations
 */
export async function putCodeRegistrations(req: CodeRegistrationRequest): Promise<CodeRegistrationResult> {
  return (await put<CodeRegistrationResult>("/api/v2/code/registrations", req)).data;
}

/**
 * 删一条登记；environment 为 null 删「各环境都算」那条
 * DELETE /api/v2/code/registrations/{namespace}/{name}
 */
export async function deleteCodeRegistration(namespace: string, service: string, environment: string | null) {
  return del<Schemas["MessageResponse"]>(`/api/v2/code/registrations/${encodeURIComponent(namespace)}/${encodeURIComponent(service)}`, environment === null ? undefined : { env: environment });
}

// ============================================================
// 出错的地方到代码：一种错误的代码位置与新旧判断、片段、一个提交改了什么、文件或目录的修改历史（code.read；私有仓库的片段与提交改动后端记审计）
// ============================================================

export type ErrorCodeView = Schemas["ErrorCodeView"];
export type ErrorCodeFrame = Schemas["ErrorCodeFrame"];
export type CodeOrigin = Schemas["CodeOrigin"];
export type CodeSnippet = Schemas["CodeSnippet"];
export type CodeCommitDetail = Schemas["CodeCommitDetail"];
export type CodePathHistory = Schemas["CodePathHistory"];

/** 按服务问代码：后端自己取这个服务的仓库与线上提交（env 空串 = 没报环境） */
export interface CodeTarget {
  namespace: string;
  service: string;
  env: string;
  /** 这个服务线上或版本历史里出现过的提交；不给 = 线上的 */
  revision?: string;
}

const targetParams = (clusterId: string, t: CodeTarget) => ({
  cluster_id: clusterId, namespace: t.namespace, service: t.service, env: t.env, ...(t.revision ? { revision: t.revision } : {}),
});

/**
 * 一种错误的代码位置与新旧判断（时间段与错误详情相同，命中同一份查询缓存）
 * GET /api/v2/errors/{fingerprint}/code
 */
export async function getErrorCode(clusterId: string, fingerprint: string, range: TimeRangeParams, signal?: AbortSignal): Promise<ErrorCodeView> {
  return (await get<ErrorCodeView>(`/api/v2/errors/${encodeURIComponent(fingerprint)}/code`, { cluster_id: clusterId, ...windowParams(range) }, signal)).data;
}

/**
 * 线上那个提交下一个文件的几行
 * GET /api/v2/code/snippet
 */
export async function getCodeSnippet(clusterId: string, t: CodeTarget, path: string, line: number, around: number, signal?: AbortSignal): Promise<CodeSnippet> {
  return (await get<CodeSnippet>("/api/v2/code/snippet", { ...targetParams(clusterId, t), path, line: String(line), before: String(around), after: String(around) }, signal)).data;
}

/**
 * 一个提交改了什么
 * GET /api/v2/code/commits/{sha}
 */
export async function getCodeCommit(clusterId: string, t: CodeTarget, sha: string, signal?: AbortSignal): Promise<CodeCommitDetail> {
  return (await get<CodeCommitDetail>(`/api/v2/code/commits/${encodeURIComponent(sha)}`, targetParams(clusterId, t), signal)).data;
}

/**
 * 以线上提交为起点、改了这个文件或目录的提交
 * GET /api/v2/code/history
 */
export async function getCodePathHistory(clusterId: string, t: CodeTarget, path: string, limit: number, signal?: AbortSignal): Promise<CodePathHistory> {
  return (await get<CodePathHistory>("/api/v2/code/history", { ...targetParams(clusterId, t), path, limit: String(limit) }, signal)).data;
}
