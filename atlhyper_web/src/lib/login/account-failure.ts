/**
 * 登录、设密码、改密码、寄验证码、确认是本人没成的原因：先看后端给的原因代码（带着规则与要等多久），没有代码时按状态码。
 * 新密码不合要求另见 passwordProblem。
 */
import { isAxiosError } from "axios";
import type { components } from "@/types/api.gen";
import { fieldProblemOf } from "@/lib/field-problem";

type Schemas = components["schemas"];
type Body = Partial<Omit<Schemas["LoginFailure"], "code">> & { code?: Schemas["ViewErrorCode"] };

export type AccountFailureKind =
  | "wrong"
  | "locked"
  | "sourceLocked"
  | "busy"
  | "disabled"
  /** 注册链接用过了、过期了 */
  | "linkInvalid"
  /** 寄到邮箱的验证码不对、过期了、用过了 */
  | "mailCodeInvalid"
  | "mailNotConfigured"
  /** 改密码该凭的换了一样（验证码与现在的密码之间） */
  | "proofChanged"
  | "emailInvalid"
  | "emailTaken"
  | "emailAlreadySet"
  | "tooMany"
  | "incomplete"
  /** 没收到回答（断网、超时）：事情可能已经做成了 */
  | "noAnswer"
  | "unknown";

export interface AccountFailure {
  kind: AccountFailureKind;
  /** wrong：连续错几次起锁、最长锁几分钟；locked / sourceLocked：还要等几分钟（向上取整）；busy：后端给了的话，还要等几秒、合几分钟 */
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
      return body.retryAfterSeconds ? { kind: "busy", params: { seconds: body.retryAfterSeconds, minutes: Math.ceil(body.retryAfterSeconds / 60) } } : plain("busy");
    case "account_disabled":
      return plain("disabled");
    case "setup_code_invalid":
      return plain("linkInvalid");
    case "mail_code_invalid":
      return plain("mailCodeInvalid");
    case "mail_not_configured":
      return plain("mailNotConfigured");
    case "password_proof_changed":
      return plain("proofChanged");
    case "email_taken":
      return plain("emailTaken");
    case "email_already_set":
      return plain("emailAlreadySet");
    case "bad_credentials":
      return { kind: "wrong", params: body.lockThreshold && body.maxLockMinutes ? { attempts: body.lockThreshold, minutes: body.maxLockMinutes } : {} };
  }
  if (fieldProblemOf(error)?.field === "email") return plain("emailInvalid");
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
