/** 允许页走不下去的原因：看原因代码，不看后端文案；地址里 failed= 带来的是授权端点给的（外部程序的请求还没走到这一页） */
import { isAxiosError } from "axios";
import { viewErrorCode } from "@/lib/view-error";

export type ConnectFailure =
  /** 过期了，或地址不完整：回到程序里重新连接 */
  | "expired"
  /** 程序发来的请求不对，或这里不信任它 */
  | "invalid"
  /** 读不到程序的说明文件 */
  | "programUnavailable"
  /** 这个安装没有打开 MCP 入口 */
  | "off"
  /** 要重新看一遍再点：停太久了；这期间换了账号 */
  | "stale"
  | "accountChanged"
  /** 登录失效了 */
  | "signedOut"
  /** 登录在点允许的同时失效，而刚允许的没收回来 */
  | "kept"
  /** 没收到回答 */
  | "noAnswer"
  | "unknown";

const BY_CODE: Partial<Record<NonNullable<ReturnType<typeof viewErrorCode>>, ConnectFailure>> = {
  connect_expired: "expired",
  connect_invalid: "invalid",
  connect_program_unavailable: "programUnavailable",
  connect_prompt_changed: "stale",
  connect_account_changed: "accountChanged",
  not_found: "off",
  login_required: "signedOut",
  session_expired: "signedOut",
  programs_kept: "kept",
};

export function connectFailure(error: unknown): ConnectFailure {
  if (isAxiosError(error) && !error.response) return "noAnswer";
  const code = viewErrorCode(error);
  return (code && BY_CODE[code]) ?? "unknown";
}

const FROM_AUTHORIZE: Record<string, ConnectFailure> = { invalid_request: "invalid", program_unavailable: "programUnavailable" };

/** 地址里 failed= 的取值；没带时为 null */
export function failedParam(value: string | null): ConnectFailure | null {
  return value === null ? null : (FROM_AUTHORIZE[value] ?? "unknown");
}
