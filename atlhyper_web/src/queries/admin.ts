/**
 * 管理类数据的取数与写操作描述（权限表、用户、审计、指令历史）
 *
 * 这些页面没有 datasource：工厂直接调用 api 层。没有权限时页面整页显示演示数据
 * （由页面自己取，不经过这里），所以查询只在有权限时启用 ——
 * 有没有权限由调用方用 useCan 得到后传进来，工厂本身不读权限状态。
 *
 * 集群注册表在 cluster-registry.ts。
 */
import { mutationOptions, queryOptions, type QueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import {
  deleteUser,
  getAuditLogs,
  getPermissionTable,
  getUserList,
  registerUser,
  updateUserRole,
  updateUserStatus,
} from "@/api/auth";
import { getCommandStatus } from "@/api/commands";
import { adminKeys, type AuditPageFilter } from "./keys";
import { REFRESH } from "./refresh";
import { listField } from "@/lib/unreadable";

/** 权限表（后端唯一权限源）。不随时间变化，不轮询 */
export function permissionTableQuery() {
  return queryOptions({
    queryKey: adminKeys.permissionTable(),
    queryFn: async ({ signal }) => (await getPermissionTable(signal)).data.data,
    staleTime: Infinity,
  });
}

// ============================================================
// 用户
// ============================================================

/** 用户列表（需要 user.manage） */
export function userListQuery(canManageUsers: boolean) {
  return queryOptions({
    queryKey: adminKeys.users(),
    queryFn: async ({ signal }) => listField((await getUserList(signal)).data.data),
    enabled: canManageUsers,
  });
}

/** 用户变了（新增 / 改角色 / 启停 / 删除），让用户列表重新取数 */
function invalidateUserList(client: QueryClient): void {
  void client.invalidateQueries({ queryKey: adminKeys.users() });
}

export interface NewUser {
  username: string;
  password: string;
  displayName?: string;
  email?: string;
  role?: number;
}

/** 新增用户 */
export function registerUserMutation() {
  return mutationOptions({
    mutationFn: (newUser: NewUser) => registerUser(newUser),
    onSuccess: (_created, _newUser, _onMutateResult, context) => invalidateUserList(context.client),
  });
}

/** 修改用户角色（唯一的提权入口） */
export function updateUserRoleMutation() {
  return mutationOptions({
    mutationFn: (change: Parameters<typeof updateUserRole>[0]) => updateUserRole(change),
    onSuccess: (_updated, _change, _onMutateResult, context) => invalidateUserList(context.client),
  });
}

/** 启用 / 禁用用户 */
export function updateUserStatusMutation() {
  return mutationOptions({
    mutationFn: (change: Parameters<typeof updateUserStatus>[0]) => updateUserStatus(change),
    onSuccess: (_updated, _change, _onMutateResult, context) => invalidateUserList(context.client),
  });
}

/** 删除用户 */
export function deleteUserMutation() {
  return mutationOptions({
    mutationFn: (userId: number) => deleteUser(userId),
    onSuccess: (_deleted, _userId, _onMutateResult, context) => invalidateUserList(context.client),
  });
}

/**
 * 审计的一页：筛选与分页在后端（列表与总数同一份条件）。翻页时先留着上一页。
 * 需要 audit.read。
 */
export function auditPageQuery(filter: AuditPageFilter, canReadAudit: boolean) {
  return queryOptions({
    queryKey: adminKeys.auditPage(filter),
    queryFn: async ({ signal }) => {
      const page = (await getAuditLogs(filter, signal)).data;
      return { items: listField(page.data), total: page.total, retentionDays: page.retentionDays };
    },
    placeholderData: (previous) => previous,
    enabled: canReadAudit,
  });
}

/**
 * 一条指令的执行结果（审计展开时取）。没有这条指令（404）返回 null，与「没取到」（抛错）分开。
 */
export function commandStatusQuery(commandId: string, enabled: boolean) {
  return queryOptions({
    queryKey: adminKeys.commandStatus(commandId),
    queryFn: async ({ signal }) => {
      try {
        return (await getCommandStatus(commandId, signal)).data;
      } catch (error) {
        if (isAxiosError(error) && error.response?.status === 404) return null;
        throw error;
      }
    },
    staleTime: REFRESH.standard,
    enabled: enabled && commandId !== "",
  });
}
