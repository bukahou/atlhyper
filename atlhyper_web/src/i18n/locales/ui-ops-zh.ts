/**
 * 写操作弹窗（调副本、重启、换镜像、重启 Pod、看容器日志、封锁 / 解封节点）的中文文案。日文在 ui-ops-ja.ts。
 * 事实与提醒的模板按后端给的代码取；{kindName} 由前端把参数里的小写类型换成类型名。
 */
export const opsZh = {
  actions: { scale: "调整副本数", restart: "重启", image: "更换镜像", restartPod: "重启 Pod", logs: "看容器日志", cordon: "封锁节点", uncordon: "解除封锁" },
  confirm: { scale: "调整", restart: "重启", image: "更换", restartPod: "重启", cordon: "封锁", uncordon: "解除封锁" },
  what: {
    scale: "会发生什么：调多会新起 Pod，调少会停掉多出来的 Pod。还在运行的 Pod 不受影响。",
    restart: "会发生什么：Pod 按滚动更新的策略一个一个换成新的，期间服务不中断。",
    image: "会发生什么：按滚动更新的策略逐个替换 Pod。新版本起不来时旧的不会被删。",
    restartPod: "会发生什么：这个 Pod 被删除，有控制器的会马上建一个新的。",
    cordon: "会发生什么：新的 Pod 不会再调度到这个节点。上面已有的 Pod 不受影响，要手动迁走。随时可以解除。",
    uncordon: "会发生什么：这个节点重新接受新的 Pod。",
  },
  facts: {
    "preview.replicas_now": "现在应有 {value} 个，{ready} 个就绪",
    "preview.pods_on_node": "节点上正在跑 {count} 个 Pod",
    "preview.owner": "属于 {kindName} {name}",
  } as Record<string, string>,
  warnings: {
    "preview.only_instance": "它是 {kindName} {name} 唯一的实例，重启期间这个服务不可用。",
    "preview.no_owner": "它没有控制器，删掉后不会再建。",
    "preview.not_ready": "现在 {value} 个里只有 {ready} 个就绪，这时候动它可能让情况更糟。",
    "preview.already_cordoned": "这个节点已经封锁了。",
    "preview.not_cordoned": "这个节点没有封锁。",
  } as Record<string, string>,
  failed: {
    invalid: "后端没有接受这次操作（参数不对或这个对象不支持）。",
    offline: "集群现在收不到指令（不在线或指令没能下发），请稍后重试。",
    timeout: "等待超时，请稍后重试。",
    forbidden: "没有权限做这个操作。",
    unknown: "没下发成功。",
    agentForbidden: "Agent 的服务账号没有这项操作的 K8s 权限。",
    agentTimeout: "Agent 执行超时，请稍后重试。",
    agentUnavailable: "Agent 暂时连不上要读的数据，请稍后重试。",
    agentRejected: "Agent 拒绝执行（来源或目标不在它允许的范围内）。",
    agentFailed: "Agent 执行失败。",
  },
  // 对象归 Argo CD 管时（与方案同一个判断；这里只提醒，照样能执行）
  argo: {
    selfHeal: "它归 Argo 应用 {app} 管，开了自动纠偏：这里改了会马上被改回 git 里的样子。要留下来，请在 git 里改。",
    autoSync: "它归 Argo 应用 {app} 管，开了自动同步：git 一有新提交就会同步，这里改的会被改回 git 里的样子。要留下来，请在 git 里改。",
    reverted: "它归 Argo 应用 {app} 管，没开自动同步：这里改了照常生效，下次同步会改回 git 里的样子。",
    unknown: "它归 Argo 应用 {app} 管，但读不到同步策略：这里改了可能被改回去。",
    unaffected: "它归 Argo 应用 {app} 管；这个操作不改 git 里的清单，不会被改回。",
    whereRepo: "git 里要改的（{repo} 的 {path} 下）：",
    where: "git 里要改的：",
  },
  previewLoading: "正在取现在的状态……",
  previewFailed: "取不到现在的状态，仍然可以执行。",
  fields: { replicas: "副本数", container: "容器", image: "新镜像", imageNow: "现在是 {image}", replicasHint: "填 0 或正整数" },
  done: {
    scale: "已下发：{name} 的副本数调到 {n}",
    restart: "已下发：滚动重启 {name}",
    image: "已下发：{container} 的镜像换成 {image}",
    restartPod: "已下发：重启 {name}",
    cordon: "已下发：{name} 不再接新 Pod",
    uncordon: "已下发：{name} 重新接新 Pod",
  },
  logs: {
    title: "容器日志 · {pod}",
    tail: "最近 {n} 行",
    note: "读容器日志会记进审计。日志只在这里显示，不会存下来。",
    empty: "没有日志输出。",
    loading: "正在从节点读取……",
    failed: "没读到日志：{reason}",
    container: "容器",
    current: "这次运行",
    previous: "上一次运行",
    noPrevious: "这个容器没重启过，没有上一次运行的日志",
  },
};
