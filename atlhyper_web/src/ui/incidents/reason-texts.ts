/**
 * 事件的结论与关键证据里原因码写成话用的几张表：告警条件的指标名、容器状态原因、K8s 事件原因（都与别处同一份）、Job 失败的原因。
 */
import { useI18n } from "@/i18n/context";
import type { ReasonTexts } from "@/lib/incident/view-format";

export function useReasonTexts(): ReasonTexts {
  const { t } = useI18n();
  return { conditionMetrics: t.ui.notify.cond.metrics, podReasons: t.ui.infra.node.pods.reasons, eventReasons: t.ui.resources.eventReason, jobReasons: t.aiops.detail.jobFailureReasons, nodeDownReasons: t.aiops.detail.nodeDownReasons, platformReasons: t.aiops.detail.platformReasons, rolloutReasons: t.aiops.detail.rolloutReasons, usualReasons: t.aiops.detail.usualReasons, otherReason: t.aiops.detail.otherReason };
}
