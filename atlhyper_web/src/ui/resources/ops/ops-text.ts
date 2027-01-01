/**
 * 写操作弹窗的文字（纯函数）：预览的事实与提醒按代码套模板；下发失败按状态码给原因（不看后端文案）。
 */
import { isAxiosError } from "axios";
import type { OpsPreviewPhrase } from "@/api/ops-preview";
import type { opsZh } from "@/i18n/locales/ui-ops-zh";
import { fill } from "@/lib/format/template";

type Params = Record<string, string | number>;

/** 一句事实或提醒；参数里的 kind（小写类型）换成类型名。模板缺失时返回 null（不显示，留日志） */
export function previewPhraseText(p: OpsPreviewPhrase, templates: Record<string, string>, kinds: Record<string, string>): string | null {
  const tpl = templates[p.code];
  if (!tpl) {
    console.error("预览代码没有模板", p.code);
    return null;
  }
  const params = { ...(p.params as Params) };
  if (typeof params.kind === "string") params.kindName = kinds[params.kind] ?? params.kind;
  return fill(tpl, params);
}

export type OpsFailure = keyof typeof opsZh.failed;

/** Agent 执行失败的类别（后端 code）→ 原因；不认识的当成一般失败 */
const AGENT_FAILURE: Record<string, OpsFailure> = {
  forbidden: "agentForbidden",
  timeout: "agentTimeout",
  unavailable: "agentUnavailable",
  rejected: "agentRejected",
  withheld: "withheld",
  own_workload: "ownWorkload",
  not_configured: "agentFailed",
  failed: "agentFailed",
};

export function opsFailure(error: unknown): OpsFailure {
  if (!isAxiosError(error)) return "unknown";
  const code = (error.response?.data as { code?: unknown } | undefined)?.code;
  // 带 Agent 失败类别的：Agent 执行了但失败；502 不带类别的（旧版 Agent）当成一般失败；其余照状态码
  if (typeof code === "string" && code in AGENT_FAILURE) return AGENT_FAILURE[code];
  // 指令历史写不进：为了留痕没有下发（与集群不在线同为 503，按代码分开说）
  if (code === "history_unavailable") return "notRecorded";
  if (error.response?.status === 502) return "agentFailed";
  switch (error.response?.status) {
    case 400:
      return "invalid";
    case 403:
      return "forbidden";
    case 503:
      return "offline";
    case 504:
      return "timeout";
    default:
      return "unknown";
  }
}
