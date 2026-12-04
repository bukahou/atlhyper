/**
 * 发送记录的标题（设置 · 通知的发送记录与顶栏的铃铛共用）：主体类型、K8s 事件原因按语言文件写成话。
 */
import { useI18n } from "@/i18n/context";
import { deliveryTitleText } from "@/lib/notify-title";
import type { NotifyDelivery } from "@/types/notify";

export function useDeliveryTitle(): (d: Pick<NotifyDelivery, "alertTitle" | "title">) => string {
  const { t } = useI18n();
  const paramTexts = { type: t.ui.incidents.subjectType, reason: t.ui.resources.eventReason };
  return (d) => deliveryTitleText(d, t.ui.notify.titles, paramTexts);
}
