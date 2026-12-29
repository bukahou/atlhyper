/**
 * 用户认证 API
 *
 * 适配 Master V2 API
 */

import type { components } from "@/types/api.gen";
import { post, get } from "./request";
import { CREDENTIALS_TIMEOUT_MS, exchangeSession, postAs } from "./session";
import type { LoginRequest } from "@/types/auth";

// ============================================================
// Master V2 响应类型
// ============================================================

// 登录响应：访问令牌在响应体，刷新令牌在 HttpOnly Cookie 里（见 api/session）
type LoginApiResponse = components["schemas"]["SessionResponse"];

// 当前主体响应
type AuthMeApiResponse = components["schemas"]["AuthMeResponse"];

// 用户列表响应
type UserListApiResponse = components["schemas"]["UserListResponse"];

// 审计日志响应
type AuditLogsApiResponse = components["schemas"]["AuditLogListResponse"];

// 通用操作响应
interface OperationResponse {
  message: string;
}

// ============================================================
// API 方法
// ============================================================

/**
 * 用户登录
 * POST /api/v2/user/login
 */
export function login(data: LoginRequest) {
  return post<LoginApiResponse>("/api/v2/user/login", data, undefined, CREDENTIALS_TIMEOUT_MS);
}

/**
 * 登录与密码的规则（无需登录）：密码几位、设定码管多久、错几次起锁
 * GET /api/v2/auth/account-rules
 */
export function getAccountRules(signal?: AbortSignal) {
  return get<components["schemas"]["AccountRulesResponse"]>("/api/v2/auth/account-rules", undefined, signal);
}

/**
 * 凭设定码设密码（无需登录），设好就登录进来
 * POST /api/v2/auth/setup
 */
export function acceptSetupCode(data: components["schemas"]["SetupRequest"]) {
  return post<components["schemas"]["PasswordSetResponse"]>("/api/v2/auth/setup", data, undefined, CREDENTIALS_TIMEOUT_MS);
}

/**
 * 改自己的密码：他的登录全部退出，这台也是。onChanged 在这台回到访客之前调
 * POST /api/v2/auth/account/password
 */
export function changeOwnPassword(data: { currentPassword: string; newPassword: string }, onChanged: (answer: components["schemas"]["PasswordChangedResponse"]) => void) {
  return exchangeSession(
    (token) => postAs<components["schemas"]["PasswordChangedResponse"]>("/api/v2/auth/account/password", data, token),
    (answer) => {
      onChanged(answer);
      return null;
    },
  );
}

/**
 * 退出别处的登录，这台留着；连着的外部程序一起断开
 * POST /api/v2/auth/account/end-other-logins
 */
export function endOtherLogins() {
  return post<components["schemas"]["EndedLoginsResponse"]>("/api/v2/auth/account/end-other-logins", {});
}

/**
 * 确认是本人（再交一次密码），这台的登录换成新的一条
 * POST /api/v2/auth/session/confirm
 */
export function confirmIdentity(password: string) {
  return exchangeSession(
    (token) => postAs<LoginApiResponse>("/api/v2/auth/session/confirm", { password }, token),
    (answer) => answer.data,
  );
}

/**
 * 获取当前主体与权限（无需登录；访客得到 0 级权限）
 * GET /api/v2/auth/me
 */
export function getMe() {
  return get<AuthMeApiResponse>("/api/v2/auth/me");
}

/**
 * 完整权限表（无需登录；角色说明页用）
 * GET /api/v2/auth/permissions
 */
export function getPermissionTable(signal?: AbortSignal) {
  return get<components["schemas"]["PermissionTableResponse"]>("/api/v2/auth/permissions", undefined, signal);
}

/**
 * 外部登录方式（无需登录；未启用时为空列表）
 * GET /api/v2/auth/providers
 */
export function getAuthProviders(signal?: AbortSignal) {
  return get<components["schemas"]["AuthProvidersResponse"]>("/api/v2/auth/providers", undefined, signal);
}

/**
 * 外部登录的出发地址（整页跳转，不走 axios）：provider 取自 getAuthProviders 的 id，next 为登录成功后回到的应用内路径
 */
export function externalLoginURL(provider: string, next: string) {
  return `/api/v2/auth/federation/${encodeURIComponent(provider)}/start?next=${encodeURIComponent(next)}`;
}

/**
 * 刚才没让进来的是哪个账号（等批准、没有通过；无需登录）：只给一次，没有时 data 为 null
 * GET /api/v2/auth/refused-account
 */
export function takeRefusedAccount(signal?: AbortSignal) {
  return get<components["schemas"]["RefusedAccountResponse"]>("/api/v2/auth/refused-account", undefined, signal);
}

/**
 * 获取用户列表（需要 user.manage）
 * GET /api/v2/user/list
 */
export function getUserList(signal?: AbortSignal) {
  return get<UserListApiResponse>("/api/v2/user/list", undefined, signal);
}

/** operation = 改动了东西；read = 读取敏感内容 */
export type AuditKind = "operation" | "read";

/**
 * 获取审计日志（需要 audit.read）
 * GET /api/v2/audit/logs
 */
export function getAuditLogs(
  params?: { userId?: number; source?: string; action?: string; kind?: AuditKind; success?: boolean; since?: string; until?: string; limit?: number; offset?: number },
  signal?: AbortSignal,
) {
  return get<AuditLogsApiResponse>("/api/v2/audit/logs", params, signal);
}

/**
 * 新建本地账号（需要 user.manage，且刚确认过是本人）：交回一次性的设定码
 * POST /api/v2/user/register
 */
export function registerUser(data: components["schemas"]["NewUserRequest"]) {
  return post<components["schemas"]["CreatedUserResponse"]>("/api/v2/user/register", data);
}

/**
 * 给一个本地账号发设定码（同上）；revokeNow = 怀疑被盗
 * POST /api/v2/user/setup-code
 */
export function issueSetupCode(data: components["schemas"]["SetupCodeRequest"]) {
  return post<components["schemas"]["SetupCodeResponse"]>("/api/v2/user/setup-code", data);
}

/**
 * 解开连续输错的锁定（需要 user.manage）
 * POST /api/v2/user/unlock
 */
export function unlockUser(id: number) {
  return post<OperationResponse>("/api/v2/user/unlock", { userId: id } satisfies components["schemas"]["UserIDRequest"]);
}

/**
 * 退出一个成员的全部登录、断开他连着的外部程序，账号不动（需要 user.manage）
 * POST /api/v2/user/end-logins
 */
export function endUserLogins(id: number) {
  return post<components["schemas"]["EndedLoginsResponse"]>("/api/v2/user/end-logins", { userId: id } satisfies components["schemas"]["UserIDRequest"]);
}

/**
 * 更新用户角色（需要 Admin 权限）
 * POST /api/v2/user/update-role
 */
export function updateUserRole(data: components["schemas"]["UserRoleUpdate"]) {
  return post<OperationResponse>("/api/v2/user/update-role", {
    userId: data.userId,
    role: data.role,
  } satisfies components["schemas"]["UserRoleUpdate"]);
}

/**
 * 更新用户状态（需要 Admin 权限）
 * POST /api/v2/user/update-status
 */
export function updateUserStatus(data: components["schemas"]["UserStatusUpdate"]) {
  return post<OperationResponse>("/api/v2/user/update-status", {
    userId: data.userId,
    status: data.status,
  } satisfies components["schemas"]["UserStatusUpdate"]);
}

/**
 * 删除用户（需要 Admin 权限）
 * POST /api/v2/user/delete
 */
export function deleteUser(id: number) {
  return post<OperationResponse>("/api/v2/user/delete", { userId: id } satisfies components["schemas"]["UserIDRequest"]);
}
