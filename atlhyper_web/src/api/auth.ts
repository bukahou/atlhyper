/**
 * 用户认证 API
 *
 * 适配 Master V2 API
 */

import type { components } from "@/types/api.gen";
import { post, get } from "./request";
import { CREDENTIALS_TIMEOUT_MS, exchangeSession, postAs } from "./session";
import type { LoginRequest } from "@/types/auth";

type Schemas = components["schemas"];

// ============================================================
// Master V2 响应类型
// ============================================================

// 登录响应：访问令牌在响应体，刷新令牌在 HttpOnly Cookie 里（见 api/session）
type LoginApiResponse = Schemas["SessionResponse"];

// 当前主体响应
type AuthMeApiResponse = Schemas["AuthMeResponse"];

// 成员名单响应
type UserListApiResponse = Schemas["UserListResponse"];

// 审计日志响应
type AuditLogsApiResponse = Schemas["AuditLogListResponse"];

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
 * 登录与密码的规则（无需登录）：密码几位、错几次起锁、能不能寄验证码
 * GET /api/v2/auth/account-rules
 */
export function getAccountRules(signal?: AbortSignal) {
  return get<Schemas["AccountRulesResponse"]>("/api/v2/auth/account-rules", undefined, signal);
}

/**
 * 凭注册链接里的码设密码（无需登录），设好就登录进来
 * POST /api/v2/auth/setup
 */
export function acceptSetupCode(data: Schemas["SetupRequest"]) {
  return post<Schemas["PasswordSetResponse"]>("/api/v2/auth/setup", data, undefined, CREDENTIALS_TIMEOUT_MS);
}

/**
 * 第一次来、忘了密码：往这个邮箱寄验证码（无需登录）。在不在名单里回答都一样
 * POST /api/v2/auth/password/start
 */
export function startPassword(data: Schemas["StartPasswordRequest"]) {
  return post<Schemas["MailCodeResponse"]>("/api/v2/auth/password/start", data, undefined, CREDENTIALS_TIMEOUT_MS);
}

/**
 * 凭验证码设密码（无需登录），设好就登录进来
 * POST /api/v2/auth/password/finish
 */
export function finishPassword(data: Schemas["FinishPasswordRequest"]) {
  return post<Schemas["PasswordSetResponse"]>("/api/v2/auth/password/finish", data, undefined, CREDENTIALS_TIMEOUT_MS);
}

/**
 * 改自己的密码，第一步：往自己的邮箱寄验证码
 * POST /api/v2/auth/account/password/code
 */
export function sendOwnPasswordCode(language: Schemas["MailLanguage"]) {
  return post<Schemas["MailCodeResponse"]>("/api/v2/auth/account/password/code", { language } satisfies Schemas["MailLanguageRequest"], undefined, CREDENTIALS_TIMEOUT_MS);
}

/** 凭验证码或现在的密码，恰好一样（该凭哪样见 getMe 的 account.passwordBy） */
type OwnPasswordChange = { newPassword: string } & ({ code: string } | { currentPassword: string });

/**
 * 改自己的密码：他的登录全部退出，这台也是。onChanged 在这台回到访客之前调
 * POST /api/v2/auth/account/password
 */
export function changeOwnPassword(data: OwnPasswordChange, onChanged: (answer: Schemas["PasswordChangedResponse"]) => void) {
  return exchangeSession(
    (token) => postAs<Schemas["PasswordChangedResponse"]>("/api/v2/auth/account/password", data, token),
    (answer) => {
      onChanged(answer);
      return null;
    },
  );
}

/**
 * 改自己的名字
 * POST /api/v2/auth/account/name
 */
export function renameOwnAccount(name: string) {
  return post<OperationResponse>("/api/v2/auth/account/name", { name } satisfies Schemas["RenameAccountRequest"]);
}

/**
 * 没有邮箱的账号补一个，第一步：往这个邮箱寄验证码（要刚确认过是本人）
 * POST /api/v2/auth/account/email/start
 */
export function startOwnEmail(data: Schemas["StartOwnEmailRequest"]) {
  return post<Schemas["MailCodeResponse"]>("/api/v2/auth/account/email/start", data, undefined, CREDENTIALS_TIMEOUT_MS);
}

/**
 * 第二步：交验证码，补上（同上）
 * POST /api/v2/auth/account/email/finish
 */
export function finishOwnEmail(data: Schemas["FinishOwnEmailRequest"]) {
  return post<OperationResponse>("/api/v2/auth/account/email/finish", data, undefined, CREDENTIALS_TIMEOUT_MS);
}

/**
 * 退出别处的登录，这台留着；连着的外部程序一起断开
 * POST /api/v2/auth/account/end-other-logins
 */
export function endOtherLogins() {
  return post<Schemas["EndedLoginsResponse"]>("/api/v2/auth/account/end-other-logins", {});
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
  return get<Schemas["PermissionTableResponse"]>("/api/v2/auth/permissions", undefined, signal);
}

/**
 * 外部登录方式（无需登录；未启用时为空列表）
 * GET /api/v2/auth/providers
 */
export function getAuthProviders(signal?: AbortSignal) {
  return get<Schemas["AuthProvidersResponse"]>("/api/v2/auth/providers", undefined, signal);
}

/**
 * 外部登录的出发地址（整页跳转，不走 axios）：provider 取自 getAuthProviders 的 id，next 为登录成功后回到的应用内路径
 */
export function externalLoginURL(provider: string, next: string) {
  return `/api/v2/auth/federation/${encodeURIComponent(provider)}/start?next=${encodeURIComponent(next)}`;
}

/**
 * 刚才没让进来的是哪个账号（无需登录）：只给一次，没有时 data 为 null
 * GET /api/v2/auth/refused-account
 */
export function takeRefusedAccount(signal?: AbortSignal) {
  return get<Schemas["RefusedAccountResponse"]>("/api/v2/auth/refused-account", undefined, signal);
}

/**
 * 成员名单（需要 user.manage）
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
 * 把几个邮箱加进成员名单，都是这一级（需要 user.manage；加管理员要刚确认过是本人）：逐个交回结果
 * POST /api/v2/user/add
 */
export function addMembers(data: Schemas["AddMembersRequest"]) {
  return post<Schemas["AddMembersResponse"]>("/api/v2/user/add", data);
}

/**
 * 改一个人在名单上的邮箱：他的登录方式全部作废，要重新注册；邮箱与现在的一样 = 让他重新注册（同上，都要确认）
 * POST /api/v2/user/change-email
 */
export function changeMemberEmail(data: Schemas["ChangeMemberEmailRequest"]) {
  return post<OperationResponse>("/api/v2/user/change-email", data);
}

/**
 * 没配发信时，给一个还没注册的人一条注册链接（同上）
 * POST /api/v2/user/setup-code
 */
export function issueSetupCode(id: number) {
  return post<Schemas["SetupCodeResponse"]>("/api/v2/user/setup-code", { userId: id } satisfies Schemas["UserIDRequest"]);
}

/**
 * 解开连续输错的锁定（需要 user.manage）
 * POST /api/v2/user/unlock
 */
export function unlockUser(id: number) {
  return post<OperationResponse>("/api/v2/user/unlock", { userId: id } satisfies Schemas["UserIDRequest"]);
}

/**
 * 退出一个成员的全部登录、断开他连着的外部程序，账号不动（需要 user.manage）
 * POST /api/v2/user/end-logins
 */
export function endUserLogins(id: number) {
  return post<Schemas["EndedLoginsResponse"]>("/api/v2/user/end-logins", { userId: id } satisfies Schemas["UserIDRequest"]);
}

/**
 * 更新用户角色（需要 Admin 权限）
 * POST /api/v2/user/update-role
 */
export function updateUserRole(data: Schemas["UserRoleUpdate"]) {
  return post<OperationResponse>("/api/v2/user/update-role", {
    userId: data.userId,
    role: data.role,
  } satisfies Schemas["UserRoleUpdate"]);
}

/**
 * 更新用户状态（需要 Admin 权限）
 * POST /api/v2/user/update-status
 */
export function updateUserStatus(data: Schemas["UserStatusUpdate"]) {
  return post<OperationResponse>("/api/v2/user/update-status", {
    userId: data.userId,
    status: data.status,
  } satisfies Schemas["UserStatusUpdate"]);
}

/**
 * 删除用户（需要 Admin 权限）
 * POST /api/v2/user/delete
 */
export function deleteUser(id: number) {
  return post<OperationResponse>("/api/v2/user/delete", { userId: id } satisfies Schemas["UserIDRequest"]);
}
