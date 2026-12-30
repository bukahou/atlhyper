/**
 * 见过的服务的身份（应用、短名字、图标、颜色、哪一组环境）与环境清单（GET /api/v2/observe/services/directory）。
 */
import type { components } from "@/types/api.gen";
import { get } from "./request";

export type ServiceDirectoryView = components["schemas"]["ServiceDirectoryView"];
export type ServiceIdentity = components["schemas"]["ServiceIdentityView"];
export type EnvironmentGroup = components["schemas"]["EnvironmentGroupView"];

export function getServiceDirectory(clusterId: string, signal?: AbortSignal) {
  return get<ServiceDirectoryView>("/api/v2/observe/services/directory", { cluster_id: clusterId }, signal);
}
