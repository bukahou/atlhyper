/**
 * 设置 · 通知「维护时段」的中文文案，以及它与「静默」两栏顶上各一句的区别。日文在 ui-maintenance-ja.ts。
 */
import type { NotifyWriteFailure } from "@/lib/notify/notify-failure";
import type { MaintenanceProblem } from "@/lib/maintenance/window-form";

export const maintenanceZh = {
  /** 静默、维护时段两栏顶上各一句：先说自己是什么，再说什么时候该用另一个（按钮切过去） */
  choose: {
    window: { lead: "维护时段：这段时间本来就会断。", rest: "里面新出的问题记成计划内的事件：不通知、不自动调查，也不算进故障的统计。", other: "只是暂时不想收通知？", go: "用静默" },
    silence: { lead: "静默：只是不发通知。", rest: "事件照常算故障，照常调查、照常进统计。", other: "事先就知道会断（重启路由器、换设备）？", go: "用维护时段" },
  },
  now: {
    active: "正在维护时段里",
    /** {name} 时段名，{end} 结束的时刻，{left} 还剩多久 */
    activeOne: "{name}：到 {end} 结束，还剩 {left}",
    idle: "现在不在维护时段里",
    /** {name} 时段名，{when} 下一次什么时候，{ahead} 多久以后 */
    next: "下一次：{name}，{when}（{ahead}）",
    noNext: "后面也没有安排",
  },
  /** 名字以 0 = 周日开头；every 用在「每周一、三」里，paren 用在日期后面的括号里 */
  weekday: { every: ["日", "一", "二", "三", "四", "五", "六"], paren: ["周日", "周一", "周二", "周三", "周四", "周五", "周六"], join: "、" },
  schedule: {
    weekly: "每周{days} {from}",
    daily: "每天 {from}",
    to: "{from}–{to}",
    /** 结束在第二天 */
    toNextDay: "{from}–次日 {to}",
    day: "{date}（{weekday}）{time}",
    /** 起止不在同一天 */
    days: "{from} – {to}",
  },
  /** 看的人的时区与时段的不一样时，再写一遍看的人这边是什么时候 */
  yours: "你这边是 {when}",
  both: "{when}，{yours}",
  listJoin: "、",
  ahead: { minutes: "{n} 分钟后", hours: "{n} 小时后", days: "{n} 天后" },
  row: {
    active: "正在进行",
    disabled: "已停用",
    ended: "已结束",
    /** 正在进行的：这一次到什么时候 */
    current: "这一次：{when}",
    next: "下一次：{when}",
    covers: "盖住：{scope}",
    edit: "修改",
    disable: "停用",
    enable: "启用",
  },
  scope: {
    all: "全部集群的全部对象",
    cluster: "集群 {cluster} 的全部对象",
    namespace: "全部集群里 {namespace} 命名空间的全部对象",
    clusterNamespace: "集群 {cluster} 里 {namespace} 命名空间的全部对象",
    subject: "全部集群里的 {subject}",
    clusterSubject: "集群 {cluster} 里的 {subject}",
    /** 命名空间与对象都填了：两样都要对得上 */
    alsoNamespace: "{scope}（命名空间须为 {namespace}）",
  },
  list: { title: "全部时段", ended: "已经结束的", full: "已经有 {n} 条，到上限了：先删掉不用的，才能再新建。", gone: "要看的那条时段已经删掉了；按它记下的事件不变。" },
  empty: {
    title: "还没有维护时段",
    body: "有些时间事先就知道会断。设一条，之后那段时间出的问题就不当故障叫人。",
    example: "比如路由器每周一早上重启：设「每周一 07:00，20 分钟」，以后每周都按计划内处理。",
    exampleName: "每周重启路由器",
    use: "照这个例子新建",
  },
  rules: {
    title: "时段里会怎样",
    items: [
      { when: "时段里新出的问题", what: "记成计划内的事件，在事件页选「计划内」看得到。不通知、不自动调查，不算进故障的统计。" },
      { when: "时段开始前就有的问题", what: "不受影响，照常通知。" },
      { when: "到时段结束还没恢复", what: "转成正常故障，马上通知、照常调查。" },
      { when: "集群失联、K8s 事件的通知", what: "时段里也先不发；到时段结束还没好，再发。" },
    ],
  },
  add: "新建维护时段",
  form: {
    createTitle: "新建维护时段",
    editTitle: "修改维护时段",
    name: "名字",
    namePlaceholder: "每周重启路由器",
    kind: "多久一次",
    kinds: { weekly: "每周", once: "只这一次" },
    weekdays: "星期几",
    startTime: "几点开始",
    startsAt: "什么时候开始",
    duration: "多长（分钟）",
    durationHint: "比实际断的时间长一点：恢复后还要确认几分钟。太长会把真的故障也算进来。",
    timeZone: "时区",
    timeZoneNow: "那里现在是 {now}",
    localTime: "按你这边的时间（{zone}）",
    /** 实时那句：{when} 什么时候起，{d} 多长，{scope} 盖住哪些 */
    preview: "{when} 起 {d}，{scope}",
    /** 还没填完：{missing} 差哪几项 */
    previewMissing: "还差：{missing}",
    scope: "盖住哪些",
    narrow: "限定范围",
    widen: "不限定",
    allNote: "全部对象都算：这段时间里真出了别的问题、又自己好了，也不会通知你。时段越短越好。",
    save: "保存",
    onlyLater: "只影响之后出的问题，已经记下的事件不变。",
    createdToast: "维护时段已新建",
    savedToast: "维护时段已保存",
  },
  /** 填得不对的，写在那一项下面。{max} 上限 */
  problems: {
    nameRequired: "填个名字，事件上会写它",
    nameTooLong: "名字最多 {max} 个字",
    weekdaysRequired: "至少选一天",
    startTimeRequired: "填几点开始",
    startsAtRequired: "填什么时候开始",
    durationInvalid: "填 1 到 {max} 之间的整数",
    alreadyOver: "这段时间已经过去了",
  } satisfies Record<MaintenanceProblem, string> as Record<MaintenanceProblem, string>,
  /** 上面那几项，在「还差」里怎么叫 */
  missing: {
    nameRequired: "名字",
    nameTooLong: "短一点的名字",
    weekdaysRequired: "星期几",
    startTimeRequired: "几点开始",
    startsAtRequired: "什么时候开始",
    durationInvalid: "多长",
    alreadyOver: "还没过去的时间",
  } satisfies Record<MaintenanceProblem, string> as Record<MaintenanceProblem, string>,
  /** 停用、启用、删除前的确认 */
  confirm: {
    disable: { title: "停用「{name}」", confirm: "停用", body: "之后这段时间出的问题照常算故障、照常通知；随时可以再启用。已经按计划内记下的事件不变。", toast: "已停用：之后出的问题照常算故障" },
    enable: { title: "启用「{name}」", confirm: "启用", body: "之后这段时间新出的问题按计划内处理：不通知、不自动调查，不算进故障的统计。", toast: "已启用" },
    delete: { title: "删除「{name}」", confirm: "删除", body: "之后这段时间出的问题照常算故障、照常通知。已经按计划内记下的事件不变。", toast: "维护时段已删除" },
  },
  failures: {
    conflict: "条数到上限了，先删掉不用的",
    notFound: "这条时段已经被删掉了",
    invalidInput: "填的内容不合规",
    sendFailed: "操作失败，请稍后重试",
    unknown: "操作失败，请稍后重试",
  } satisfies Record<NotifyWriteFailure, string> as Record<NotifyWriteFailure, string>,
};
