/**
 * AIOps 的取数描述 —— 事件的 AI 报告与深度分析
 *
 * 这些接口需要 ai.analyze 权限：有没有权限由调用方用 useCan 得到后传进来，工厂本身不读权限状态。
 */
import { mutationOptions } from "@tanstack/react-query";
import { triggerAnalysis } from "@/api/aiops";
import { aiopsKeys } from "./keys";

/**
 * 触发深度分析（变量是补充说明：重新调查时带，开始调查时不带）。
 * 触发成功（包括「已在进行中」）就重取这起事件的调查结果（它会变成「正在查」，由调查结果的查询接着轮询）。
 */
export function triggerAnalysisMutation(incidentId: string) {
  return mutationOptions({
    mutationFn: (note?: string) => triggerAnalysis(incidentId, note),
    onSuccess: (_accepted, _variables, _onMutateResult, context) => {
      void context.client.invalidateQueries({ queryKey: aiopsKeys.investigation(incidentId) });
    },
  });
}
