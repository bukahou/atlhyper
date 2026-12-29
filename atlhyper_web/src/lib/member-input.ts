/**
 * 成员管理的输入整理与失败归类（纯函数）。是不是邮箱、能不能加由后端说，这里只把贴进来的一段字拆开。
 */
import { isAxiosError } from "axios";
import type { components } from "@/types/api.gen";
import { fieldProblemOf } from "./field-problem";

const SEPARATORS = /[\s,;，；、]+/;
/** 从邮件里复制来的「名字 <邮箱>」：名字里可以有逗号（带引号时） */
const NAMED = /(?:"[^"]*"\s*|[^,;，；、<>"]*)<([^<>\s]+)>/g;

/** 比邮箱时只有 A–Z 不分大小写，同后端（database.NormalizeEmail）；toLowerCase 会把别的字符也变成英文字母 */
const caseless = (email: string): string => email.replace(/[A-Z]/g, (letter) => letter.toLowerCase());

/** 贴进来的几个邮箱，一行一个或用逗号、分号、空格隔开；同一个只算一次 */
export function pastedEmails(text: string): string[] {
  const emails = new Map<string, string>();
  for (const line of text.split("\n")) {
    for (const email of line.replace(NAMED, " $1 ").split(SEPARATORS)) {
      const key = caseless(email);
      if (email && !emails.has(key)) emails.set(key, email);
    }
  }
  return [...emails.values()];
}

export const sameEmail = (a: string, b: string): boolean => a.trim() !== "" && caseless(a.trim()) === caseless(b.trim());

export type MemberWriteFailure = "emailTaken" | "lastAdmin" | "protected" | "disabled" | "linksKept" | "sessionsKept" | "programsKept" | "mailConfigured" | "notFound" | "invalidInput" | "unknown";

const BY_CODE: Partial<Record<components["schemas"]["ViewErrorCode"], MemberWriteFailure>> = {
  email_taken: "emailTaken",
  last_admin: "lastAdmin",
  member_protected: "protected",
  account_disabled: "disabled",
  setup_codes_kept: "linksKept",
  sessions_kept: "sessionsKept",
  programs_kept: "programsKept",
  mail_configured: "mailConfigured",
  not_found: "notFound",
};

/** 成员管理没成的原因：看原因代码，不看后端文案 */
export function memberWriteFailure(error: unknown): MemberWriteFailure {
  if (!isAxiosError<{ code?: components["schemas"]["ViewErrorCode"] }>(error)) return "unknown";
  const known = error.response?.data?.code && BY_CODE[error.response.data.code];
  return known ?? (error.response?.status === 400 ? "invalidInput" : "unknown");
}

/** 改邮箱没成，怪填的那一格时是哪一种；不怪它时为 null */
export function emailProblem(error: unknown): "invalid" | "taken" | null {
  if (fieldProblemOf(error)?.field === "email") return "invalid";
  return memberWriteFailure(error) === "emailTaken" ? "taken" : null;
}
