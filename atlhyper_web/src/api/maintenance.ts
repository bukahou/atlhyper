/**
 * 维护时段（要 notify.manage）：这段时间里新出的问题按计划内的中断记。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { del, get, post, put } from "./request";

export type MaintenanceWindow = components["schemas"]["MaintenanceWindow"];
export type MaintenanceWindowRequest = components["schemas"]["MaintenanceWindowRequest"];
export type MaintenanceLimits = components["schemas"]["MaintenanceWindowLimits"];

/** 全部时段（先后由后端排：正在进行的、还没到的、停用的、已结束的）与填表要用的上限 */
export interface MaintenanceWindowList {
  windows: MaintenanceWindow[];
  limits: MaintenanceLimits;
}

export async function listMaintenanceWindows(signal?: AbortSignal): Promise<MaintenanceWindowList> {
  const { data, limits } = (await get<{ data: MaintenanceWindow[]; limits: MaintenanceLimits }>("/api/v2/maintenance-windows", undefined, signal)).data;
  return { windows: data, limits };
}

/** 新建：哪一项不合规 400（error 写明）；条数到上限 409 */
export async function createMaintenanceWindow(input: MaintenanceWindowRequest): Promise<void> {
  await post("/api/v2/maintenance-windows", input);
}

/** 整体替换，停用 / 启用也用它；只影响之后新出的问题。没有这一条 404 */
export async function updateMaintenanceWindow(id: number, input: MaintenanceWindowRequest): Promise<void> {
  await put(`/api/v2/maintenance-windows/${encodeURIComponent(String(id))}`, input);
}

export async function deleteMaintenanceWindow(id: number): Promise<void> {
  await del(`/api/v2/maintenance-windows/${encodeURIComponent(String(id))}`);
}
