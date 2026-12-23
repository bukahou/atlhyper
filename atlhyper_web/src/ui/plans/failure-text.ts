import { isAxiosError } from "axios";

/** 方案的写操作失败：按后端给的错误码说为什么，没登记的写通用的一句 */
export function planFailureText(err: unknown, errors: Record<string, string>, fallback: string): string {
  const code = isAxiosError(err) ? err.response?.data?.code : undefined;
  return (typeof code === "string" && errors[code]) || fallback;
}
