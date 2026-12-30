/** 変更タイムライン（/changes）の日本語文言。形は ui-changes-zh.ts と同じ */
import type { changesPageZh } from "./ui-changes-zh";

export const changesPageJa: typeof changesPageZh = {
  crumb: "変更",
  title: "変更",
  desc: "クラスタのリリース、スケール、設定変更、定期ジョブ、AtlHyper からの操作と AtlHyper 自身の設定変更。新しい順。各行に変更元を記載。",
  allOf: "すべての変更 →",
  allNamespaces: "すべての名前空間",
  namespace: "名前空間",
  allKinds: "すべての種類",
  kind: "種類",
  origin: "変更元",
  allOrigins: "すべての変更元",
  entity: "対象：{entity}",
  clearEntity: "すべての対象を表示",
  total: "この期間に {n} 件（同じリリースは 1 行にまとめて表示）",
  windowFixed: "{from} から {to}（インシデントの時間軸）",
  windowRange: "{from} から {to}",
  windowEntity: "この対象の直近 30 日",
  more: "さらに {n} 行さかのぼる",
  refresh: "更新",
  empty: "この期間に変更はありません。",
  today: "今日",
  yesterday: "昨日",
  dayCount: "{n} 件",
  routine: "通常の動き {n} 件",
  routineKinds: { job_finished: "ジョブ完了 {n}", cronjob_started: "定期ジョブ開始 {n}", scale: "HPA のスケール {n}" },
  kinds: {
    rollout: "リリース", scale: "スケール", config_changed: "ConfigMap / Secret の変更", cronjob_started: "定期ジョブ開始", job_finished: "Job 終了",
    node_cordoned: "ノード封鎖", node_uncordoned: "ノード封鎖解除", node_rebooted: "ノード再起動", node_nic_down: "ノードの NIC 切断", command: "AtlHyper からの操作", plan_executed: "プラン実行", plan_rolled_back: "プランの差し戻し",
    setting_changed: "AtlHyper の設定", pod_image_changed: "Pod イメージのその場変更",
  },
};
