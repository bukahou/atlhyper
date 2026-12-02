/**
 * 认证相关类型定义
 * 基于后端实际响应格式定义
 */
import type { components } from "./api.gen";

// 登录请求
export interface LoginRequest {
  username: string;
  password: string;
}

// 用户信息（登录响应中的 user 字段）
export interface UserInfo {
  id: number;
  username: string;
  displayName: string;
  email: string;
  role: number; // 0=member, 1=viewer, 2=operator, 3=admin
}

// 登录响应
export interface LoginResponse {
  cluster_ids: string[];
  token: string;
  user: UserInfo;
}

// 用户列表项（匹配后端 UserDTO JSON 格式）
/** 用户列表的一行（类型由 api/openapi.yaml 生成）：status 1=启用 0=禁用；lastLoginAt 没登录过没有；lastActiveAdmin 的不能删除、禁用、降级 */
export type UserListItem = components["schemas"]["UserListItem"];

/** 角色值 0–3（0=Member 1=Viewer 2=Operator 3=Admin） */
export type UserRoleValue = UserListItem["role"];

/** 下拉框选中的等级（字符串）→ 角色值；不在 0–3 时为 null */
export function parseUserRole(raw: string): UserRoleValue | null {
  const n = Number(raw);
  return n === 0 || n === 1 || n === 2 || n === 3 ? n : null;
}

/** 审计记录（类型由 api/openapi.yaml 生成）；commandId = 这次操作下发的指令，展开时用它查执行结果 */
export type AuditLogItem = components["schemas"]["AuditLog"];
/** 审计记录的动作名与对象名（规格的枚举；界面的翻译表按它定义，旧记录里可能有已不再使用的名字） */
export type AuditActionName = components["schemas"]["AuditActionName"];
export type AuditResourceName = components["schemas"]["AuditResourceName"];

// 角色常量（0 = 成员：与访客权限完全相同）
export const UserRole = {
  MEMBER: 0,
  VIEWER: 1,
  OPERATOR: 2,
  ADMIN: 3,
} as const;

// 权限（与后端 middleware/permission.go 一一对应，由 /api/v2/auth/me 下发）
export type Permission =
  | "cluster.read" | "events.read" | "metrics.read" | "slo.read"
  | "apm.summary.read" | "logs.stats.read" | "aiops.read"
  | "workload.env.read" | "logs.read" | "traces.read" | "commands.read"
  | "github.status.read" | "ai.chat" | "profiles.read"
  | "secret.read" | "pod.logs.read" | "cluster.operate" | "audit.read"
  | "notify.manage" | "slo.manage" | "ai.analyze" | "ai.settings.read" | "ai.conversation.delete" | "incident.manage" | "genai.content.read"
  | "user.manage" | "ai.settings.write" | "github.manage" | "clusters.manage";

// 当前主体（GET /api/v2/auth/me）：访客与身份无效者 user = null、level = 0
export interface AuthMe {
  user: UserInfo | null;
  level: number;
  permissions: Permission[];
}

// 完整权限表（GET /api/v2/auth/permissions）：某一级拥有 minLevel <= 该级的全部权限
interface PermissionTableRow {
  permission: Permission;
  minLevel: number;
}

export interface PermissionTable {
  levels: number[];
  rows: PermissionTableRow[];
}

// 外部登录方式（GET /api/v2/auth/providers；未启用时为空列表）
export interface AuthProvider {
  id: string;
  displayName: string;
}
