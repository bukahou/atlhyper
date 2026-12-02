/**
 * AIOps 的取数描述 —— 事件的 AI 报告与深度分析
 *
 * 这些接口需要 ai.analyze 权限：有没有权限由调用方用 useCan 得到后传进来，工厂本身不读权限状态。
 */
import { mutationOptions } from "@tanstack/react-query";
import { triggerAnalysis } from "@/api/aiops";
import { type AnalysisWatch } from "@/lib/analysis-poll";
import { aiopsKeys } from "./keys";

/**
 * 触发深度分析。
 *
 * 触发成功（包括「已在进行中」）就把跟踪状态置为 running，轮询随即开始，不必等下一次查询来发现它在跑；
 * 新界面的调查结果也随即重取（它会变成「正在查」）。
 */
export function triggerAnalysisMutation(incidentId: string) {
  return mutationOptions({
    mutationFn: () => triggerAnalysis(incidentId),
    onSuccess: (_accepted, _variables, _onMutateResult, context) => {
      const running: AnalysisWatch = { phase: "running", startedAtMs: Date.now() };
      context.client.setQueryData<AnalysisWatch>(aiopsKeys.analysisStatus(incidentId), running);
      void context.client.invalidateQueries({ queryKey: aiopsKeys.investigation(incidentId) });
    },
  });
}
