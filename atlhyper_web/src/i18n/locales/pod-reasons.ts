/**
 * 容器 / Pod 状态原因（K8s 的 reason 原值 → 话）只有这一份：资源清单、节点详情、⌘K、Pod 与工作负载抽屉、
 * 通知「容器出问题」的条件、设计规范页「怎么说话」、事件的原因（含检测自己的 RecentCrash / NotReady）都取它。
 * 资源页没列到的原因显示原值（K8s 自己的叫法）；事件的原因没列到时写通用说法。中文与后端 aiops/display_problem.go 逐条相同（后端测试核对）。
 */
export const podReasonsZh: Record<string, string> = {
  CrashLoopBackOff: "反复被终止",
  OOMKilled: "内存超限被终止",
  ImagePullBackOff: "拉不到镜像",
  ErrImagePull: "拉不到镜像",
  InvalidImageName: "镜像名不对",
  CreateContainerConfigError: "配置有误",
  CreateContainerError: "容器建不起来",
  RunContainerError: "容器起不来",
  ContainerCannotRun: "容器起不来",
  StartError: "启动出错",
  ContainerCreating: "正在创建",
  PodInitializing: "正在初始化",
  Error: "出错退出",
  Completed: "正常结束",
  DeadlineExceeded: "超过时限被终止",
  Evicted: "被驱逐",
  ContainerStatusUnknown: "状态不明",
  Terminating: "Pod 正在被删除",
  RecentCrash: "刚崩溃过，已重启",
  NotReady: "没就绪",
};

export const podReasonsJa: Record<string, string> = {
  CrashLoopBackOff: "強制終了の繰り返し",
  OOMKilled: "メモリ上限超過で強制終了",
  ImagePullBackOff: "イメージを取得できない",
  ErrImagePull: "イメージを取得できない",
  InvalidImageName: "イメージ名が不正",
  CreateContainerConfigError: "設定の誤り",
  CreateContainerError: "コンテナを作成できない",
  RunContainerError: "コンテナを起動できない",
  ContainerCannotRun: "コンテナを起動できない",
  StartError: "起動エラー",
  ContainerCreating: "作成中",
  PodInitializing: "初期化中",
  Error: "エラーで終了",
  Completed: "正常終了",
  DeadlineExceeded: "期限超過で終了",
  Evicted: "退避された",
  ContainerStatusUnknown: "状態不明",
  Terminating: "Pod の削除中",
  RecentCrash: "直前にクラッシュして再起動",
  NotReady: "準備できていない",
};
