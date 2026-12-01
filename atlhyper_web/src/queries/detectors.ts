/**
 * 系统自带检测的取数与开关（设置 · 通知「告警条件」页签下方）。要 notify.manage —— 有没有由调用方传进来；
 * 没有时页面用演示数据（不经过这里）。
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import { listDetectors, setDetector, type DetectorKey } from "@/api/detectors";
import { notifyKeys } from "./keys";

export function detectorsQuery(canManageNotifications: boolean) {
  return queryOptions({
    queryKey: notifyKeys.detectors(),
    queryFn: ({ signal }) => listDetectors(signal),
    enabled: canManageNotifications,
  });
}

/** 开关一项；成功后重取列表 */
export function setDetectorMutation() {
  return mutationOptions({
    mutationFn: ({ key, enabled }: { key: DetectorKey; enabled: boolean }) => setDetector(key, enabled),
    onSuccess: (_d, _v, _onMutateResult, context) => context.client.invalidateQueries({ queryKey: notifyKeys.detectors() }),
  });
}
