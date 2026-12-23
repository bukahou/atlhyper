/**
 * 「发布卡住」的原因码（新版本停在哪一步）→ 话；与后端 aiops 的那一份逐条相同（后端测试核对）
 */
export const rolloutReasonsZh: Record<string, string> = {
  image_pull: "拉不到镜像",
  crashing: "起来就退出",
  cannot_start: "建不起来",
  unschedulable: "新的 Pod 排不上节点",
  not_ready: "在运行，就绪检查一直没过",
  no_pods: "建不出新的 Pod",
  starting: "还没起来",
};

export const rolloutReasonsJa: Record<string, string> = {
  image_pull: "イメージを取得できない",
  crashing: "起動してもすぐ終了する",
  cannot_start: "コンテナを作成できない",
  unschedulable: "新しい Pod を配置できるノードがない",
  not_ready: "動いているが、Readiness チェックを一度も通っていない",
  no_pods: "新しい Pod を作成できない",
  starting: "まだ起動していない",
};

export const rolloutReasonsEn: Record<string, string> = {
  image_pull: "image can’t be pulled",
  crashing: "exits right after starting",
  cannot_start: "container can’t be created",
  unschedulable: "no node can take the new Pods",
  not_ready: "running, but its readiness check has never passed",
  no_pods: "new Pods can’t be created",
  starting: "not up yet",
};
