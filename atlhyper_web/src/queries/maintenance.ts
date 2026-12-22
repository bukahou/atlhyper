/**
 * 维护时段的取数与写操作（设置 · 通知「维护时段」）。要 notify.manage —— 有没有由调用方传进来；没有时页面用演示数据（不经过这里）。
 * 状态与下一次由后端按现在算出，慢速轮询：到点会自己变成「正在进行」、过后变回下一次。
 */
import { mutationOptions, queryOptions, type QueryClient } from "@tanstack/react-query";
import { createMaintenanceWindow, deleteMaintenanceWindow, listMaintenanceWindows, updateMaintenanceWindow, type MaintenanceWindowRequest } from "@/api/maintenance";
import { notifyKeys } from "./keys";
import { REFRESH } from "./refresh";
import { withFields } from "@/lib/unreadable";

export function maintenanceWindowsQuery(canManageNotifications: boolean) {
  return queryOptions({
    queryKey: notifyKeys.maintenanceWindows(),
    queryFn: async ({ signal }) => withFields(await listMaintenanceWindows(signal), "windows"),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: canManageNotifications,
  });
}

const refetchList = (client: QueryClient) => client.invalidateQueries({ queryKey: notifyKeys.maintenanceWindows() });

/** 新建（id 为 null）或整体替换一条（停用 / 启用也用它）；失败时也重取：那一条可能已经被别人删了、条数可能已经到上限 */
export function saveMaintenanceWindowMutation() {
  return mutationOptions({
    mutationFn: ({ id, input }: { id: number | null; input: MaintenanceWindowRequest }) => (id === null ? createMaintenanceWindow(input) : updateMaintenanceWindow(id, input)),
    onSettled: (_saved, _error, _variables, _onMutateResult, context) => refetchList(context.client),
  });
}

export function deleteMaintenanceWindowMutation() {
  return mutationOptions({
    mutationFn: (id: number) => deleteMaintenanceWindow(id),
    onSettled: (_deleted, _error, _id, _onMutateResult, context) => refetchList(context.client),
  });
}
