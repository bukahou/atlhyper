/**
 * K8s リソース一覧（インフラ · 18 種類）の日本語文言。形は ui-resources-zh.ts と同じ。
 */
import type { resourcesZh } from "./ui-resources-zh";

export const resourcesJa: typeof resourcesZh = {
  title: "K8s リソース",
  kinds: {
    deployment: "Deployment", statefulset: "StatefulSet", daemonset: "DaemonSet", job: "Job", cronjob: "CronJob",
    pod: "Pod", service: "Service", ingress: "Ingress", networkpolicy: "NetworkPolicy",
    persistentvolume: "PersistentVolume", persistentvolumeclaim: "PersistentVolumeClaim",
    configmap: "ConfigMap", secret: "Secret", serviceaccount: "ServiceAccount",
    resourcequota: "ResourceQuota", limitrange: "LimitRange", namespace: "Namespace", event: "K8s イベント",
  },
  hints: {
    deployment: "ステートレスなサービス。行をクリックするとレプリカ数の変更、再起動、イメージの変更ができます。",
    statefulset: "データベースなどステートフルなサービス。インスタンスごとに固定の名前と専用のストレージがあります。",
    daemonset: "すべてのノードで 1 つずつ動くプログラム。",
    job: "一度実行して終わるタスク。",
    cronjob: "定期実行のタスク。",
    pod: "クラスターで動いているすべてのインスタンス。",
    service: "Pod のグループにアクセスするためのクラスター内の固定アドレス。",
  },
  sections: { workloads: "ワークロード", instances: "インスタンス", network: "ネットワーク", storage: "ストレージ", config: "設定", policy: "ポリシーと名前空間", records: "記録" },
  filter: "名前で探す",
  all: "すべて",
  abnormal: "正常でないもの",
  total: "全 {count} 件",
  shown: "全 {count} 件中 {shown} 件",
  empty: "この種類のオブジェクトはまだありません。",
  noMatch: "条件に合うものはありません。",
  notYet: "この種類の一覧は準備中です。",
  cols: {
    name: "名前", namespace: "名前空間", ready: "準備完了", image: "イメージ", updated: "最終更新", storage: "ストレージ", desired: "期待数",
    status: "状態", completed: "完了", started: "開始", duration: "所要時間", schedule: "実行タイミング", lastRun: "前回",
    lastResult: "前回の結果", suspended: "一時停止", restarts: "再起動", cpu: "CPU", memory: "メモリ", node: "ノード", age: "稼働時間",
    type: "種類", clusterIP: "クラスター内アドレス", ports: "ポート", backends: "背後の Pod",
  },
  workload: { ready: "すべて準備完了", updating: "リリース中", degraded: "一部が未準備", down: "すべて未準備", stopped: "レプリカ 0" },
  job: { running: "実行中", succeeded: "成功", failed: "失敗", pending: "未開始" },
  suspended: "一時停止中",
  notSuspended: "—",
  none: "—",
  durationS: "{n} 秒",
  durationM: "{n} 分",
  durationH: "{n} 時間",
};
