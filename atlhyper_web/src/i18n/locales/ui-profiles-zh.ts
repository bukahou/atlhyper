/**
 * 服务详情「剖析」页签的中文文案。日文在 ui-profiles-ja.ts。
 */
export const profilesZh = {
  tab: "剖析",
  capture: "抓一次剖析",
  kinds: { cpu: "CPU 时间", heap: "内存被谁占着", goroutine: "协程都停在哪" } as Record<string, string>,
  kindShort: { cpu: "CPU", heap: "堆内存", goroutine: "协程" } as Record<string, string>,
  flameTitle: { cpu: "CPU 时间花在哪", heap: "内存被谁占着", goroutine: "协程都停在哪" } as Record<string, string>,
  topTitle: { cpu: "占得最多的", heap: "占得最多的", goroutine: "停得最多的地方" } as Record<string, string>,
  topCols: { what: "在做什么", whatBlocked: "停在哪", value: "占多少" },
  capturedBy: "{time} · {pod} · {who}",
  capturedFor: "抓了 {s} 秒",
  byPlan: "AtlHyper 建议，方案 {id}",
  legend: { own: "自己的代码", lib: "库和运行时", blocked: "停住的地方", hint: "从上往下是谁调用谁。越宽占得越多。鼠标移上去看数。" },
  other: "其它",
  share: "占全部",
  labels: {
    "profile.idle_conns": "空闲的连接，在等下一个请求",
    "profile.runtime_bg": "运行时的后台工作",
    "profile.telemetry": "上报链路和指标",
  } as Record<string, string>,
  notes: {
    "profile.blocked_on_db": "{count} 个协程停在数据库调用上（占 {pct}%）。",
    "profile.blocked_most": "停得最多的是 {function}：{count} 个协程（占 {pct}%）。",
    "profile.top_own": "占得最多的是自己的代码 {function}（{pct}%）。",
    "profile.top_lib": "占得最多的是库里的 {function}（{pct}%），自己的代码不是大头。",
  } as Record<string, string>,
  listFailed: "抓过的剖析没取到",
  noneYet: "这个服务还没抓过剖析。",
  // 没有看剖析的权限时结论那一行：{lock} =「要『查看者』权限才能看」
  lockedLine: "剖析的结论与火焰图里有函数名和代码结构，{lock}。",
  history: "抓过的",
  historyAside: "结果保存 30 天",
  units: { goroutines: "{n} 个", bytes: "{n}", nanoseconds: "{n}" } as Record<string, string>,
  notInstrumented: "这个服务不能抓剖析",
  reasons: {
    no_pods: "认不出这个服务的 Pod：最近 7 天的链路里没标它的 Deployment，也没有同名的 K8s Service 或工作负载。",
    no_pprof_port: "这个服务的 Pod 没有打开剖析端口。",
  } as Record<string, string>,
  howTo: "Go 服务引入 net/http/pprof，在单独的端口上提供 /debug/pprof/，并在容器上把这个端口命名为 {port}；目标命名空间有入站网络策略时，放开这个端口给 AtlHyper 的 Station。",
  modal: {
    title: "抓一次剖析",
    pod: "哪个 Pod",
    kind: "看什么",
    seconds: "抓多久",
    secondsN: "{n} 秒",
    what: "会发生什么：Station 直接连这个 Pod 的剖析端口取一份数据，服务照常运行。CPU 剖析期间会有少量额外开销。",
    submit: "开始抓",
    running: "正在抓…",
    failed: "没抓到：{reason}",
    reasonsFailed: {
      invalid_params: "这个 Pod 不能抓，或参数不对",
      upstream_unavailable: "连不上剖析端口，或超时了",
    } as Record<string, string>,
    done: "已抓到",
  },
};
