/**
 * 连不连得上后端：分清「没人回答」和「回答了，说不行」。
 *
 * 没人回答 = 网络错误、超时，或回应是前面的代理替它写的（网关的 502 / 503 / 504；本站自己转发时连不上后端，回的是纯文字的 502）。
 * 后端自己回的出错都是带 error 或 code 的 JSON，那是「有人回答」—— 没权限、上游超时、内部出错都不算连不上。
 */
import { isAxiosError, isCancel } from "axios";
import { SessionUnavailableError } from "@/lib/session-token";

/** 这个回应是不是后端自己写的：5xx 要看内容（代理写的不是这种 JSON），其余状态码一律算 */
export function answeredByServer(status: number, body: unknown): boolean {
  if (status < 500) return true;
  const fields = body as { error?: unknown; code?: unknown } | null | undefined;
  return typeof fields === "object" && fields !== null && (typeof fields.error === "string" || typeof fields.code === "string");
}

/** 这个请求失败是不是因为连不上后端 */
export function isUnreachable(error: unknown): boolean {
  if (error instanceof SessionUnavailableError) return error.unreachable;
  if (!isAxiosError(error) || isCancel(error)) return false;
  if (!error.response) return true;
  return !answeredByServer(error.response.status, error.response.data);
}

export interface ConnectionState {
  down: boolean;
  /** 最后一次收到后端回应的时刻（毫秒）；打开后还没收到过为 null */
  lastOkAt: number | null;
}

export interface ConnectionMonitorDeps {
  /** 探一次：有后端的回应为 true */
  probe: () => Promise<boolean>;
  now: () => number;
  /** 过一会儿再执行（间隔由调用方定） */
  schedule: (run: () => void) => void;
  /** 断开、恢复时各通知一次 */
  onChange: (state: ConnectionState) => void;
}

export interface ConnectionMonitor {
  /** 收到了后端的回应（不论成功失败） */
  reportOk(): void;
  /** 有请求没人回答：先探一次确认，探不到才算断（单个慢查询超时不算） */
  reportLost(): void;
}

export function createConnectionMonitor({ probe, now, schedule, onChange }: ConnectionMonitorDeps): ConnectionMonitor {
  let lastOkAt: number | null = null;
  let down = false;
  let checking = false;

  const reportOk = () => {
    lastOkAt = now();
    if (!down) return;
    down = false;
    onChange({ down, lastOkAt });
  };

  const check = async () => {
    checking = true;
    const startedAt = lastOkAt;
    const ok = await probe().catch(() => false);
    checking = false;
    if (ok) return reportOk();
    // 探的时候别的请求收到了回应：以它为准
    if (lastOkAt !== startedAt) return;
    if (!down) {
      down = true;
      onChange({ down, lastOkAt });
    }
    schedule(() => {
      if (down && !checking) void check();
    });
  };

  return {
    reportOk,
    reportLost: () => {
      if (!down && !checking) void check();
    },
  };
}
