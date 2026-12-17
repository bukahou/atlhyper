/**
 * 代码改动：一个服务在一段时间前后带进来的提交（按发布前后镜像的提交号；没有提交号时按时间）。要 code.read。
 */
import type { components } from "@/types/api.gen";
import { get } from "./request";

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
