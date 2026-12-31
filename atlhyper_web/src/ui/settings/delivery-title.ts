/**
 * 发送记录的标题（设置 · 通知的发送记录与顶栏的铃铛共用）：主体类型、K8s 事件原因按语言文件写成话；
 * 知道出了什么事的与事件列表同一句，其余的主证据（信号类型 + 原因码）与事件详情的关键证据同一套叫法；方案的说明带上改动类型与对象。
 */
import { useI18n } from "@/i18n/context";
import { signalReasonText } from "@/lib/incident/view-format";
import type { IncidentSignal } from "@/types/incident-view";
import { deliveryTitleText } from "@/lib/notify-title";
import type { NotifyDelivery } from "@/types/notify";
import { fill } from "@/ui/format/template";
import { useReasonTexts } from "@/ui/incidents/reason-texts";
import { useWhatTexts } from "@/ui/incidents/useWhat";

export function useDeliveryTitle(): (d: Pick<NotifyDelivery, "alertTitle" | "title"> & Partial<Pick<NotifyDelivery, "what" | "kind">>) => string {
  const { t } = useI18n();
  const reasonTexts = useReasonTexts();
  const what = useWhatTexts();
  const paramTexts = { type: t.ui.incidents.subjectType, reason: t.ui.resources.eventReason, problem: { ...t.ui.what.middleware.problems, "": t.ui.what.middleware.unknown } };
  const signalNames = t.aiops.detail.signalName as Record<string, string>;
  const problem = (signal: string, cause: string) => {
    const reason = signalReasonText(signal as IncidentSignal, cause, reasonTexts);
    return (signalNames[signal] ?? signal) + (reason ? fill(t.ui.join.paren, { text: reason }) : "");
  };
  const extras = { problem, planSuffix: t.ui.notify.titlePlanSuffix, planChanges: t.ui.resources.change.planChange, shared: t.ui.what.shared, what, dependency: t.ui.notify.dependency, dependencyOn: t.ui.notify.dependencyOn };
  return (d) => deliveryTitleText(d, t.ui.notify.titles, paramTexts, extras);
}
