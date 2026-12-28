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
  endUserLogins,
  getAuditLogs,
  getPermissionTable,
  getUserList,
  issueSetupCode,
  registerUser,
  unlockUser,
  updateUserRole,
  updateUserStatus,
} from "@/api/auth";
import { getCommandStatus } from "@/api/commands";
import type { components } from "@/types/api.gen";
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
    queryFn: async ({ signal }) => {
      const { data, onlyExternalAdmins } = (await getUserList(signal)).data;
      return { users: listField(data), onlyExternalAdmins };
    },
    enabled: canManageUsers,
  });
}

/** 用户变了（新增 / 改角色 / 启停 / 删除），让用户列表重新取数 */
function invalidateUserList(client: QueryClient): void {
  void client.invalidateQueries({ queryKey: adminKeys.users() });
}

export type SetupCode = components["schemas"]["SetupCode"];

/**
 * 新增用户。设定码只经 deliver 交给调用方的本地状态，⛔ 不作为结果返回（结果会留在缓存里）；
 * null = 账号建好了、码没发出来，在列表里再给他发一次
 */
export function registerUserMutation() {
  return mutationOptions({
    mutationFn: async ({ user, deliver }: { user: components["schemas"]["NewUserRequest"]; deliver: (code: SetupCode | null) => void }) => {
      deliver((await registerUser(user)).data.data.setupCode);
    },
    onSuccess: (_created, _newUser, _onMutateResult, context) => invalidateUserList(context.client),
  });
}

/** 给一个本地账号发设定码；码同样只经 deliver 交出去 */
export function issueSetupCodeMutation() {
  return mutationOptions({
    mutationFn: async ({ userId, revokeNow, deliver }: { userId: number; revokeNow: boolean; deliver: (code: SetupCode) => void }) => {
      deliver((await issueSetupCode({ userId, revokeNow })).data.data);
    },
    onSuccess: (_issued, _request, _onMutateResult, context) => invalidateUserList(context.client),
  });
}

/** 退出一个成员的全部登录（账号不动） */
export function endUserLoginsMutation() {
  return mutationOptions({ mutationFn: async (userId: number) => (await endUserLogins(userId)).data.data });
}

/** 解开连续输错的锁定 */
export function unlockUserMutation() {
  return mutationOptions({
    mutationFn: (userId: number) => unlockUser(userId),
    onSuccess: (_unlocked, _userId, _onMutateResult, context) => invalidateUserList(context.client),
  });
}

/** 修改用户角色（唯一的提权入口） */
export function updateUserRoleMutation() {
  return mutationOptions({
    mutationFn: (change: Parameters<typeof updateUserRole>[0]) => updateUserRole(change),
    // 没成也重取：有一种没成是「等级改了，没用掉的设定码没作废」
    onSettled: (_updated, _error, _change, _onMutateResult, context) => invalidateUserList(context.client),
  });
}

/** 启用 / 禁用用户 */
export function updateUserStatusMutation() {
  return mutationOptions({
    mutationFn: (change: Parameters<typeof updateUserStatus>[0]) => updateUserStatus(change),
    // 没成也重取：有一种没成是「停用了，他连着的外部程序没断干净」
    onSettled: (_updated, _error, _change, _onMutateResult, context) => invalidateUserList(context.client),
  });
}

/** 删除用户 */
export function deleteUserMutation() {
  return mutationOptions({
    mutationFn: (userId: number) => deleteUser(userId),
    onSettled: (_deleted, _error, _userId, _onMutateResult, context) => invalidateUserList(context.client),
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
