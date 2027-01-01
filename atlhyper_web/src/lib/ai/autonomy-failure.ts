import { viewErrorCode } from "@/lib/view-error";

/** 保存档位失败时说哪一句：深度分析没分配模型 / 设置不合格 / 其它 */
export function autonomyFailureKey(error: unknown): "noAnalysisModel" | "invalid" | "failed" {
  switch (viewErrorCode(error)) {
    case "analysis_not_configured":
      return "noAnalysisModel";
    case "invalid_params":
      return "invalid";
    default:
      return "failed";
  }
}
