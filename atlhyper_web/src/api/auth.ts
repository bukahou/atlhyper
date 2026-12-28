/**
 * 用户认证 API
 *
 * 适配 Master V2 API
 */

import type { components } from "@/types/api.gen";
import { post, get } from "./request";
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
  return post<LoginApiResponse>("/api/v2/user/login", data);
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
 * 注册用户（需要 Admin 权限）
 * POST /api/v2/user/register
 */
export function registerUser(data: { username: string; password: string; displayName?: string; email?: string; role?: number }) {
  return post<OperationResponse>("/api/v2/user/register", {
    username: data.username,
    password: data.password,
    displayName: data.displayName,
    email: data.email,
    role: data.role,
  });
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
  return post<OperationResponse>("/api/v2/user/delete", { userId: id } satisfies components["schemas"]["UserDeleteRequest"]);
}
