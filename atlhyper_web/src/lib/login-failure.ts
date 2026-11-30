/**
 * 登录失败的原因（按状态码，不看后端文案）：401 账号或密码不对；403 账号停用；429 试得太频繁；400 没填全。
 */
import { isAxiosError } from "axios";

export type LoginFailure = "wrong" | "disabled" | "tooMany" | "incomplete" | "unknown";

export function loginFailure(error: unknown): LoginFailure {
  if (!isAxiosError(error)) return "unknown";
  switch (error.response?.status) {
    case 401:
      return "wrong";
    case 403:
      return "disabled";
    case 429:
      return "tooMany";
    case 400:
      return "incomplete";
    default:
      return "unknown";
  }
}
