/**
 * 用户管理的输入校验与失败归类（纯函数，新旧界面共用）。后端仍是唯一的裁决方。
 */
import { isAxiosError } from "axios";
import type { NewUser } from "@/queries/admin";
import { emailValidator } from "./email";

export interface NewUserDraft {
  username: string;
  password: string;
  displayName: string;
  email: string;
  role: number;
}

type NewUserProblem = "usernameRequired" | "passwordRequired" | "emailInvalid";

export function newUserProblems(draft: NewUserDraft): NewUserProblem[] {
  const problems: NewUserProblem[] = [];
  if (!draft.username.trim()) problems.push("usernameRequired");
  if (!draft.password) problems.push("passwordRequired");
  if (draft.email.trim() && !emailValidator(draft.email.trim())) problems.push("emailInvalid");
  return problems;
}

/** 请求体：选填的空着不传；密码原样（不去空格） */
export function newUserBody(draft: NewUserDraft): NewUser {
  return {
    username: draft.username.trim(),
    password: draft.password,
    role: draft.role,
    ...(draft.displayName.trim() ? { displayName: draft.displayName.trim() } : {}),
    ...(draft.email.trim() ? { email: draft.email.trim() } : {}),
  };
}

type UserWriteFailure = "conflict" | "notFound" | "invalidInput" | "unknown";

/**
 * 按状态码归类，不看后端文案。409 有两种：新建时账号被占；删除 / 停用 / 降级最后一个启用中的管理员。
 */
export function userWriteFailure(error: unknown): UserWriteFailure {
  if (!isAxiosError(error)) return "unknown";
  switch (error.response?.status) {
    case 409:
      return "conflict";
    case 404:
      return "notFound";
    case 400:
      return "invalidInput";
    default:
      return "unknown";
  }
}

/** 后端按规则判出的不合格（400 FieldError 带 problem）；不是这种错误时返回 null */
export function userRuleProblem(error: unknown): { field: string; problem: string; params: Record<string, unknown> } | null {
  if (!isAxiosError(error) || error.response?.status !== 400) return null;
  const body = error.response.data as { field?: unknown; problem?: unknown; params?: unknown } | undefined;
  if (typeof body?.field !== "string" || typeof body.problem !== "string") return null;
  return { field: body.field, problem: body.problem, params: (body.params as Record<string, unknown>) ?? {} };
}
