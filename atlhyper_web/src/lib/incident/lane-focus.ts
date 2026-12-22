/**
 * 故障链服务一环的链路证据画哪几块、各写哪一句：全部照后端给的字段（traceFocus / errorsReason / errorsBasis / otherErrorGroups / slowRequests）。
 */
import type { LaneEvidence } from "@/api/aiops";

type Focus = Pick<LaneEvidence, "traceFocus" | "errorGroup" | "otherErrorGroups" | "errorsReason" | "errorsBasis" | "slowRequests">;

export interface LaneFocus {
  /** 画这一种错误（指纹） */
  errorGroup: string | null;
  /** 这个服务上另外还挂着几种错误；0 = 没有别的，null = 没读到（两种写法不同） */
  otherErrors: number | null;
  /** 画失败的请求，并写明为什么没认出是哪一种错误；affected = 这个服务自己没有异常信号，是调用出事的服务失败才被连带的 */
  failedRequests: { reason: "none" | "unavailable" | "beyond_retention"; affected: boolean } | null;
  /** 画最慢的请求 */
  slowRequests: boolean;
}

export function laneFocus(x: Focus): LaneFocus {
  const error = x.traceFocus === "error_group" && x.errorGroup !== "";
  return {
    errorGroup: error ? x.errorGroup : null,
    otherErrors: error ? x.otherErrorGroups : null,
    // 原因没给时按「没读到」写，不说成没有
    failedRequests: x.traceFocus === "failed_requests" ? { reason: x.errorsReason || "unavailable", affected: x.errorsBasis === "affected" } : null,
    slowRequests: x.slowRequests,
  };
}
