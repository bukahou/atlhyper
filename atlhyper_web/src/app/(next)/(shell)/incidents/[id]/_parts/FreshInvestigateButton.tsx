"use client";

/**
 * 重新调查（不带说明）：以空说明发起深度分析，后端不附上一次的结论，从头查一遍。
 * 与「补充说明，重新调查」同一个接口、同一个权限（ai.analyze）；发起中禁用并显示进行中，之后卡片转为「正在调查」。
 */
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { triggerAnalysisMutation } from "@/queries/aiops-ai";
import { Btn } from "@/ui/primitives/basic";

export function FreshInvestigateButton({ id }: { id: string }) {
  const { t } = useI18n();
  const s = t.ui.incidents.investigation;
  const can = useCan();
  const start = useMutation(triggerAnalysisMutation(id));
  if (!can("ai.analyze")) return null;
  return (
    <Btn
      small
      icon="spark"
      title={s.freshHint}
      disabled={start.isPending}
      onClick={() => start.mutate(undefined, { onSuccess: () => toast(s.freshSubmitted), onError: () => toast.error(s.startFailed) })}
    >
      {start.isPending ? t.ui.common.working : s.fresh}
    </Btn>
  );
}
