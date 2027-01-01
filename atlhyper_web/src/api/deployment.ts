/**
 * Deployment API
 *
 * 后端已完成 model → atlhyper_master/shared/model 扁平化转换，前端直接使用
 */

import type { CommandResponse, OpsImageRequest, OpsScaleRequest, OpsTargetRequest } from "./commands";
import { post } from "./request";

/**
 * Deployment 扩缩容（需要 Operator 权限）
 * POST /api/v2/ops/deployments/scale
 */
export function scaleDeployment(data: { ClusterID: string; Namespace: string; Name: string; Kind?: string; Replicas: number }) {
  return post<CommandResponse>("/api/v2/ops/deployments/scale", {
    clusterId: data.ClusterID,
    namespace: data.Namespace,
    name: data.Name,
    replicas: data.Replicas,
  } satisfies OpsScaleRequest);
}

/**
 * Deployment 滚动重启（需要 Operator 权限）
 * POST /api/v2/ops/deployments/restart
 */
export function restartDeployment(data: { ClusterID: string; Namespace: string; Name: string }) {
  return post<CommandResponse>("/api/v2/ops/deployments/restart", {
    clusterId: data.ClusterID,
    namespace: data.Namespace,
    name: data.Name,
  } satisfies OpsTargetRequest);
}

/**
 * Deployment 更新镜像（需要 Operator 权限）
 * POST /api/v2/ops/deployments/image
 */
export function updateDeploymentImage(data: { ClusterID: string; Namespace: string; Name: string; Kind?: string; ContainerName?: string; NewImage: string; OldImage?: string }) {
  return post<CommandResponse>("/api/v2/ops/deployments/image", {
    clusterId: data.ClusterID,
    namespace: data.Namespace,
    name: data.Name,
    container: data.ContainerName || "",
    image: data.NewImage,
  } satisfies OpsImageRequest);
}
