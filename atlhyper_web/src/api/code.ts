/**
 * 代码改动：一个服务在一段时间前后带进来的提交（按发布前后镜像的提交号；没有提交号时按时间）。要 code.read。
 */
import type { components } from "@/types/api.gen";
import { get } from "./request";

export type CodeChanges = components["schemas"]["CodeChanges"];
export type CodeCommit = components["schemas"]["CodeCommit"];

export interface CodeChangesParams {
  namespace: string;
  service: string;
  /** RFC 3339 */
  from: string;
  to: string;
  /** 只看这段时间里的发布（变更时间线里看某一次发布带进来的提交） */
  releaseOnly?: boolean;
}

export async function getCodeChanges(clusterId: string, p: CodeChangesParams, signal?: AbortSignal): Promise<CodeChanges> {
  return (await get<CodeChanges>("/api/v2/code/changes", { cluster_id: clusterId, namespace: p.namespace, service: p.service, from: p.from, to: p.to, ...(p.releaseOnly ? { release_only: "true" } : {}) }, signal)).data;
}
