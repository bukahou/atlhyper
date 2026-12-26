/**
 * 方案改动类型（PlanChange.kind）的名字：设置 · AI 的白名单、变更时间线里「方案执行 / 已改回」都用这一份。
 */
import type { components } from "@/types/api.gen";

type PlanChangeKind = components["schemas"]["PlanChange"]["kind"];

export const planChangeKindsZh: Record<PlanChangeKind, string> = {
  scale: "调副本数",
  update_image: "换镜像",
  restart: "滚动重启",
  set_resources: "改 CPU / 内存",
  rollback_image: "回到上一次的镜像",
  capture_profile: "抓协程剖析",
};

export const planChangeKindsJa: Record<PlanChangeKind, string> = {
  scale: "レプリカ数を変更",
  update_image: "イメージを変更",
  restart: "ローリング再起動",
  set_resources: "CPU / メモリを変更",
  rollback_image: "前回のイメージに戻す",
  capture_profile: "goroutine プロファイルを取得",
};

export const planChangeKindsEn: Record<PlanChangeKind, string> = {
  scale: "Scale",
  update_image: "Update image",
  restart: "Rolling restart",
  set_resources: "Set CPU / memory",
  rollback_image: "Roll back image",
  capture_profile: "Capture profile",
};
