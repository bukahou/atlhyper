/**
 * 加载、出错、没有数据、没有权限、数据过期这几种状态的中文文案。日文在 ui-states-ja.ts。
 */
import type { ViewErrorCode } from "@/lib/view-error";
import type { CollectionReason } from "@/api/list-collection";
import type { FreshnessSignal } from "@/types/observe";

export const statesZh = {
  filter: "筛选",
  statusLabel: "状态",
  filterChip: "{label}：{value}",
  moreRows: "另外 {n} 个",
  fewerRows: "收起",
  loading: "加载中",
  loadingRange: "正在查 {span}的数据，时间范围长的要多等几秒",
  loadFailed: "这一块没取到数据",
  // 收到的内容和这一版网页对不上（主控与网页一个换了新版、一个还没换）
  unreadable: "收到的内容和这一页对不上，多半是 AtlHyper 正在更新。更新完会自己恢复，也可以重试。",
  newVersion: {
    ready: "AtlHyper 更新了，刷新页面后才能接着看",
    unsaved: "AtlHyper 更新了。页面上有没保存的内容，存好之后再刷新",
    reload: "刷新",
    reloaded: "AtlHyper 更新了，页面已经自动刷新",
  },
  optionsFailed: "{all}（别的选项没取到）",
  refreshFailed: "刷新失败，显示的是 {time} 取到的数据",
  noMatch: "按现在的筛选一条都没有。",
  clearFilters: "清除筛选",
  // 这个来源从来没有过数据：下一步做什么
  never: {
    traces: "还没有收到过链路。应用用 OpenTelemetry 把链路发到集群里的采集器后，一两分钟内这里会有。",
    logs: "还没有收到过日志。采集器开始收日志后，一两分钟内这里会有。",
    metrics: "还没有收到过节点指标。采集器在每个节点上跑起来后，一两分钟内这里会有。",
    slo: "还没有收到过入口的数据。入口网关的指标接进采集器、有请求经过后，这里会有。",
    k8s: "这个集群还没有上报数据。Station 连上后一分钟内会有。",
  } satisfies Record<FreshnessSignal, string>,
  // 精简安装：没有采集器与 ClickHouse
  noTelemetryTitle: "这个集群没有装遥测",
  noTelemetryDesc: "链路、日志、指标和 SLO 靠采集器（OpenTelemetry Collector）和 ClickHouse，这次安装没有带上，所以这一页没有内容。资源、事件、变更和操作不受影响。",
  noTelemetryHow: "要装上：用安装包装的，升级时把 telemetry.enabled 设为 true。",
  noTelemetryShort: "没有装遥测，装上才有",
  noSnapshot: "这个集群还没有上报数据。Station 连上后一分钟内会有。",
  noSnapshotShort: "还没有上报数据",
  noClusterTitle: "还没有集群在上报",
  noClusterDesc: "登记一个集群、部署 Station，一两分钟后这里就有数据。",
  registerNeeds: "登记集群要{need}。{hint}",
  goRegister: "去登记",
  lockedSee: "要更高的权限才能看",
  lockedDo: "要更高的权限才能做",
  lockedNeedSee: "要「{level}」权限才能看",
  lockedNeedDo: "要「{level}」权限才能做",
  // 句子里的「要…才能…」：{need} 填这两个
  needLevel: "「{level}」权限",
  needHigher: "更高的权限",
  lockedLogin: "登录后，由管理员开通权限。",
  lockedAskAdmin: "请管理员给你开通。",
  checkingAccess: "正在确认权限…",
  // 连不上后端：与「没有集群」「没权限」分开说
  connection: {
    lost: "连不上 AtlHyper，正在重连",
    showing: "页面上的数据停在 {time}，连上后自动刷新",
    title: "连不上 AtlHyper",
    autoRetry: "正在重连，连上后自动刷新，不用重新打开页面。",
    notAnswered: "这次没取到",
    accessUnknown: "没取到你的权限",
    clusterUnknown: "集群列表没取到",
    clusterAwaiting: "还没报上来数据",
  },
  // {need}：要哪一级才能看（useLockText）；{hint}：登录 / 请管理员开通
  demoBanner: "这一页是演示数据：{need}。{hint}",
  stale: "数据旧了 · 最后是 {time}",
  staleNever: "数据旧了 · 这个来源还没有过数据",
  // 资源列表这一类这一轮采没采到（按后端给的 collection.state / reason）
  collection: {
    reused: "这一轮没采到，显示的是 {time} 采到的",
    reusedUnknown: "这一轮没采到，显示的是之前采到的",
    missing: "这一轮没采到，不代表集群里没有",
    missingSince: "这一轮没采到（最后一次采到是 {time}），不代表集群里没有",
    // 详情：找不到这个对象，而这一类这一轮没采到
    detailMissing: "这一轮没采到这一类，不代表这个对象不在了",
    detailMissingSince: "这一轮没采到这一类（最后一次采到是 {time}），不代表这个对象不在了",
    // 从某一类数出来的个数（命名空间里的 Pod 数等）沿用上次时标在个数旁
    countReused: "上次的",
    // {base}：上面几句；{reason}：下面的原因
    withReason: "{base}。{reason}",
    // 空状态的说法后面补上是哪一次采到的（{base}：那一类自己的空状态，{note}：上面几句）
    emptyWithNote: "{base}（{note}）",
    reasons: {
      no_permission: "Station 没有读这一类的权限",
      agent_silent: "Station 太久没有上报",
      not_reported: "这个集群的 Station 或 v3 的 Agent 不上报这一类",
    } satisfies Record<CollectionReason, string>,
  },
  // 新接口出错时的原因（按 ViewError.code）；缺一个码类型检查不过
  viewErrors: {
    invalid_params: "查询条件不对，请调整后再试",
    not_found: "要找的对象不在了",
    cluster_offline: "这个集群的 Station 现在连不上",
    upstream_timeout: "Station 没在时限内回答，请缩小范围后再试",
    upstream_unavailable: "Station 那边暂时取不到这项数据",
    history_unavailable: "指令历史暂时写不进，为了留痕没有下发，集群没有改动",
    forbidden_field: "这个筛选条件要更高的权限",
    code_not_readable: "这个服务的代码读不了（不知道仓库、仓库读不了，或没连 GitHub）",
    revision_unknown: "不知道这个服务线上跑的是哪个提交，或这个提交不是它跑过的",
    environment_required: "这个服务在几个环境里跑的代码不一样，要先选一个环境",
    environment_unknown: "见过这个服务，但不在这个环境里",
    file_too_large: "有这个文件，但太大，没有读",
    code_host_limited: "GitHub 限流中，稍后再试",
    plan_state: "方案现在的状态不允许这样做",
    owner_changed: "处理人刚被别人改过，刷新后再操作",
    new_usual_changed: "事件已经不是刚才的样子，请刷新后再看",
    plan_expired: "方案已经作废",
    plan_superseded: "方案来自的调查已被更新的调查取代，方案已作废",
    plan_incident_recovered: "事件刚恢复，没有执行；方案还在，要执行请再批准一次",
    plan_command_taken: "指令已经被 Station 取走，撤不掉了",
    plan_not_to_verify: "这份方案现在不用核实",
    plan_incident_changed: "事件刚又出问题了，没有执行；看一眼现在的情况再批准",
    target_busy: "这个对象正有别的操作在进行",
    argo_managed: "这个对象归 Argo CD 管，改动要在 git 里改",
    hpa_managed: "这个对象归 HPA 管，副本数要在 HPA 上改",
    target_missing: "集群里找不到这个对象或容器",
    target_replaced: "这个对象已被删掉、又建了同名的，现在的不是方案当初看的那一个，没有执行",
    suggestion_stale: "建议是按旧的情况算的，没有生成方案；等下一次计算后再试",
    lower_unproven: "证明不了实际用量中间一直有读数，调低申请只给估算，没有生成方案",
    plan_result_pending: "指令没能下发，集群没有改动；结果暂时写不进库，恢复后自动补记",
    postmortem_state: "复盘现在的状态不允许这样做",
    postmortem_edited: "这份复盘有人改过，重新起草要先确认",
    drafting: "AI 正在起草，稍后再试",
    internal: "服务出错了，稍后再试",
    no_snapshot: "这个集群还没有上报数据",
    not_collected: "这一轮没采到这一类，不能确定对象还在不在",
    bad_credentials: "账号或密码不对",
    account_locked: "账号暂时锁住了",
    analysis_not_configured: "深度分析还没有分配模型",
    rate_limited: "刚做过，稍后再试",
    login_required: "要先登录",
    session_expired: "登录已过期，请重新登录",
  } satisfies Record<ViewErrorCode, string>,
};
