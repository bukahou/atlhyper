/**
 * 登录失败的原因：先看后端给的原因代码（锁住了 / 账号或密码不对，带锁定规则），没有代码时按状态码。
 * 403 账号停用；429 没有代码 = 同一来源试得太频繁；400 没填全。
 */
import { isAxiosError } from "axios";
import type { components } from "@/types/api.gen";

type LoginFailureBody = components["schemas"]["LoginFailure"];
type LoginFailureKind = "wrong" | "locked" | "disabled" | "tooMany" | "incomplete" | "unknown";

export interface LoginFailureInfo {
  kind: LoginFailureKind;
  /** wrong：连续错几次会锁、锁几分钟；locked：还要等几分钟（向上取整） */
  params: Record<string, number>;
}

export function loginFailure(error: unknown): LoginFailureInfo {
  if (!isAxiosError(error)) return { kind: "unknown", params: {} };
  const body = (error.response?.data ?? {}) as Partial<LoginFailureBody>;
  if (body.code === "account_locked") return { kind: "locked", params: { minutes: Math.max(1, Math.ceil((body.retryAfterSeconds ?? 60) / 60)) } };
  if (body.code === "bad_credentials" && body.maxAttempts && body.lockMinutes) {
    return { kind: "wrong", params: { attempts: body.maxAttempts, minutes: body.lockMinutes } };
  }
  switch (error.response?.status) {
    case 401:
      return { kind: "wrong", params: {} };
    case 403:
      return { kind: "disabled", params: {} };
    case 429:
      return { kind: "tooMany", params: {} };
    case 400:
      return { kind: "incomplete", params: {} };
    default:
      return { kind: "unknown", params: {} };
  }
}
