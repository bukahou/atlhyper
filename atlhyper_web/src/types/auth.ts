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

/** 登录着的人（类型由 api/openapi.yaml 生成）：name 是现成的称呼，页面直接用；username 第三方账号多半没有 */
export type UserInfo = components["schemas"]["AuthMeUser"];
/** 本人能改自己账号上的哪几样：能不能改名字、改密码凭什么、能不能补一个邮箱 */
export type OwnAccount = components["schemas"]["OwnAccount"];

/** 成员名单上的一行（类型由 api/openapi.yaml 生成）：status 1=启用 0=停用；还没注册的没有 registeredAt；能对他做哪几件在 actions 里 */
export type MemberListItem = components["schemas"]["UserListItem"];
export type MemberAction = components["schemas"]["MemberAction"];

/** 角色值 0–3（0=Member 1=Viewer 2=Operator 3=Admin） */
export type UserRoleValue = MemberListItem["role"];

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

// 权限（类型由 api/openapi.yaml 生成；规格与后端 middleware/permission.go 由测试核对一致，由 /api/v2/auth/me 下发）
export type Permission = components["schemas"]["Permission"];

// 当前主体（GET /api/v2/auth/me）：访客与身份无效者 user、account = null，level = 0
export type AuthMe = components["schemas"]["AuthMe"];

// 完整权限表（GET /api/v2/auth/permissions）：某一级拥有 minLevel <= 该级的全部权限
export type PermissionTable = components["schemas"]["PermissionTable"];

// 外部登录方式（GET /api/v2/auth/providers；未启用时为空列表）
export type AuthProvider = components["schemas"]["AuthProvider"];
