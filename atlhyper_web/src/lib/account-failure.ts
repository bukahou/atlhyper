/**
 * 登录、凭设定码设密码、改密码、确认是本人没成的原因：先看后端给的原因代码（带着规则与要等多久），没有代码时按状态码。
 * 新密码不合要求另见 passwordProblem。
 */
import { isAxiosError } from "axios";
import type { components } from "@/types/api.gen";
import { fieldProblemOf } from "./field-problem";

type Schemas = components["schemas"];
type Body = Partial<Omit<Schemas["LoginFailure"], "code">> & { code?: Schemas["ViewErrorCode"] };

export type AccountFailureKind =
  | "wrong"
  | "locked"
  | "sourceLocked"
  | "busy"
  | "disabled"
  | "codeInvalid"
  | "tooMany"
  | "incomplete"
  /** 没收到回答（断网、超时）：事情可能已经做成了 */
  | "noAnswer"
  | "unknown";

export interface AccountFailure {
  kind: AccountFailureKind;
  /** wrong：连续错几次起锁、最长锁几分钟；locked / sourceLocked：还要等几分钟（向上取整） */
  params: Record<string, number>;
}

const plain = (kind: AccountFailureKind): AccountFailure => ({ kind, params: {} });
const waiting = (kind: AccountFailureKind, seconds = 60): AccountFailure => ({ kind, params: { minutes: Math.max(1, Math.ceil(seconds / 60)) } });

export function accountFailure(error: unknown): AccountFailure {
  if (!isAxiosError(error)) return plain("unknown");
  if (!error.response) return plain("noAnswer");
  const body = (error.response.data ?? {}) as Body;
  switch (body.code) {
    case "account_locked":
      return waiting("locked", body.retryAfterSeconds);
    case "source_locked":
      return waiting("sourceLocked", body.retryAfterSeconds);
    case "rate_limited":
      return plain("busy");
    case "account_disabled":
      return plain("disabled");
    case "setup_code_invalid":
      return plain("codeInvalid");
    case "bad_credentials":
      return { kind: "wrong", params: body.lockThreshold && body.maxLockMinutes ? { attempts: body.lockThreshold, minutes: body.maxLockMinutes } : {} };
  }
  switch (error.response.status) {
    case 401:
      return plain("wrong");
    case 429:
      return plain("tooMany");
    case 400:
      return plain("incomplete");
    default:
      return plain("unknown");
  }
}

/** 新密码不合要求：原因代码与参数（规则只在后端）；不是这种错误时返回 null */
export function passwordProblem(error: unknown): { problem: string; params: Record<string, string | number> } | null {
  const p = fieldProblemOf(error);
  return p?.field === "password" ? { problem: p.problem, params: p.params as Record<string, string | number> } : null;
}

/** 做这件事要先确认是本人（⛔ 不是登录失效）：怎么确认。不是这种错误时返回 null */
export function reauthNeeded(error: unknown): Schemas["ReauthFailure"] | null {
  if (!isAxiosError<Partial<Schemas["ReauthFailure"]>>(error)) return null;
  const body = error.response?.data;
  return error.response?.status === 403 && body?.code === "reauth_required" && body.method ? (body as Schemas["ReauthFailure"]) : null;
}
