/**
 * 管理类数据的取数与写操作描述（权限表、成员、审计、指令历史）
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
  addMembers,
  changeMemberEmail,
  deleteUser,
  endUserLogins,
  getAuditLogs,
  getPermissionTable,
  getUserList,
  issueSetupCode,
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
// 成员
// ============================================================

/** 成员名单（需要 user.manage），连同加成员时可给的等级与一次最多几个 */
export function userListQuery(canManageUsers: boolean) {
  return queryOptions({
    queryKey: adminKeys.users(),
    queryFn: async ({ signal }) => {
      const { data, onlyExternalAdmins, assignableRoles, defaultRole, maxPerAdd } = (await getUserList(signal)).data;
      return { members: listField(data), onlyExternalAdmins, assignableRoles, defaultRole, maxPerAdd };
    },
    enabled: canManageUsers,
  });
}

/** 名单变了（加人、改等级、启停、删除……），让它重新取数 */
function invalidateUserList(client: QueryClient): void {
  void client.invalidateQueries({ queryKey: adminKeys.users() });
}

export type AddedMember = components["schemas"]["AddMembersResponse"]["data"][number];

/** 把几个邮箱加进名单；交回逐个的结果 */
export function addMembersMutation() {
  return mutationOptions({
    mutationFn: async (request: Parameters<typeof addMembers>[0]) => (await addMembers(request)).data.data,
    onSuccess: (_added, _request, _onMutateResult, context) => invalidateUserList(context.client),
  });
}

/** 改名单上的邮箱、让他重新注册（交他现在的邮箱） */
export function changeMemberEmailMutation() {
  return mutationOptions({
    mutationFn: (change: Parameters<typeof changeMemberEmail>[0]) => changeMemberEmail(change),
    // 没成也重取：有一种没成是「邮箱换了，连着的外部程序没断干净」
    onSettled: (_changed, _error, _change, _onMutateResult, context) => invalidateUserList(context.client),
  });
}

export type SetupCode = components["schemas"]["SetupCode"];

/**
 * 没配发信时，给一个还没注册的人一条注册链接。链接只经 deliver 交给调用方的本地状态，⛔ 不作为结果返回（结果会留在缓存里）。
 * 没成也重取：可能是发信刚配上，用不着了
 */
export function issueSetupCodeMutation() {
  return mutationOptions({
    mutationFn: async ({ userId, deliver }: { userId: number; deliver: (code: SetupCode) => void }) => {
      deliver((await issueSetupCode(userId)).data.data);
    },
    onSettled: (_issued, _error, _request, _onMutateResult, context) => invalidateUserList(context.client),
  });
}

/** 退出一个成员的全部登录（账号不动） */
export function endUserLoginsMutation() {
  return mutationOptions({
    mutationFn: async (userId: number) => (await endUserLogins(userId)).data.data,
    onSettled: (_ended, _error, _userId, _onMutateResult, context) => invalidateUserList(context.client),
  });
}

/** 解开连续输错的锁定 */
export function unlockUserMutation() {
  return mutationOptions({
    mutationFn: (userId: number) => unlockUser(userId),
    onSuccess: (_unlocked, _userId, _onMutateResult, context) => invalidateUserList(context.client),
  });
}

/** 改一个成员的等级 */
export function updateUserRoleMutation() {
  return mutationOptions({
    mutationFn: (change: Parameters<typeof updateUserRole>[0]) => updateUserRole(change),
    // 没成也重取：有一种没成是「等级改了，给过的链接没作废」
    onSettled: (_updated, _error, _change, _onMutateResult, context) => invalidateUserList(context.client),
  });
}

/** 启用、停用一个成员 */
export function updateUserStatusMutation() {
  return mutationOptions({
    mutationFn: (change: Parameters<typeof updateUserStatus>[0]) => updateUserStatus(change),
    // 没成也重取：有一种没成是「停用了，他连着的外部程序没断干净」
    onSettled: (_updated, _error, _change, _onMutateResult, context) => invalidateUserList(context.client),
  });
}

/** 从名单里删除 */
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
