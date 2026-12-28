/**
 * 用户管理的输入校验与失败归类（纯函数，新旧界面共用）。最终以后端校验为准。
 */
import { isAxiosError } from "axios";
import type { components } from "@/types/api.gen";
import { emailValidator } from "./email";
import { fieldProblemOf } from "./field-problem";

export interface NewUserDraft {
  username: string;
  displayName: string;
  email: string;
  role: number;
}

type NewUserProblem = "usernameRequired" | "emailInvalid";

export function newUserProblems(draft: NewUserDraft): NewUserProblem[] {
  const problems: NewUserProblem[] = [];
  if (!draft.username.trim()) problems.push("usernameRequired");
  if (draft.email.trim() && !emailValidator(draft.email.trim())) problems.push("emailInvalid");
  return problems;
}

/** 请求体：选填的空着不传。没有密码：本人凭交回来的设定码自己设 */
export function newUserBody(draft: NewUserDraft): components["schemas"]["NewUserRequest"] {
  return {
    username: draft.username.trim(),
    role: draft.role,
    ...(draft.displayName.trim() ? { displayName: draft.displayName.trim() } : {}),
    ...(draft.email.trim() ? { email: draft.email.trim() } : {}),
  };
}

export type UserWriteFailure = "usernameTaken" | "lastAdmin" | "protected" | "disabled" | "codesKept" | "sessionsKept" | "programsKept" | "notFound" | "invalidInput" | "unknown";

const BY_CODE: Partial<Record<components["schemas"]["ViewErrorCode"], UserWriteFailure>> = {
  username_taken: "usernameTaken",
  last_admin: "lastAdmin",
  member_protected: "protected",
  account_disabled: "disabled",
  setup_codes_kept: "codesKept",
  sessions_kept: "sessionsKept",
  programs_kept: "programsKept",
  not_found: "notFound",
};

/** 成员管理没成的原因：看原因代码，不看后端文案 */
export function userWriteFailure(error: unknown): UserWriteFailure {
  if (!isAxiosError<{ code?: components["schemas"]["ViewErrorCode"] }>(error)) return "unknown";
  const known = error.response?.data?.code && BY_CODE[error.response.data.code];
  return known ?? (error.response?.status === 400 ? "invalidInput" : "unknown");
}

/** 后端按规则判出的不合格（400 FieldError 带 problem）；不是这种错误时返回 null */
export const userRuleProblem = fieldProblemOf;
