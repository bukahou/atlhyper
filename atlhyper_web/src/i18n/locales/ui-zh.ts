/**
 * 界面的中文文案。日文在 ui-ja.ts，类型由本文件推出（types/i18n-ui.ts），两边必须同形。
 * 说话的方式照设计规范页「怎么说话」：不出现内部写法和英文状态词。
 */
import { capacityZh } from "./ui-capacity-zh";
import { infraZh } from "./ui-infra-zh";
import { platformZh } from "./ui-platform-zh";
import { environmentZh } from "./ui-environment-zh";
import { insightZh } from "./ui-insight-zh";
import { resourcesZh } from "./ui-resources-zh";
import { opsZh } from "./ui-ops-zh";
import { credentialsZh } from "./ui-credentials-zh";
import { servicesZh } from "./ui-services-zh";
import { conformanceZh } from "./ui-conformance-zh";
import { codeSourcesZh } from "./ui-codesources-zh";
import { codeLocateZh } from "./ui-codelocate-zh";
import { podSeriesZh } from "./ui-podseries-zh";
import { profilesZh } from "./ui-profiles-zh";
import { logsZh } from "./ui-logs-zh";
import { errorsZh } from "./ui-errors-zh";
import { incidentPageZh } from "./ui-incident-page-zh";
import { aiAppsZh } from "./ui-aiapps-zh";
import { tracesZh } from "./ui-traces-zh";
import { sloZh } from "./ui-slo-zh";
import { incidentsZh } from "./ui-incidents-zh";
import { expectedZh } from "./ui-expected-zh";
import { whatZh } from "./ui-what-zh";
import { glanceZh } from "./ui-glance-zh";
import { incidentListZh } from "./ui-incident-list-zh";
import { maintenanceZh } from "./ui-maintenance-zh";
import { homeZh } from "./ui-home-zh";
import { releaseAfterZh } from "./ui-release-after-zh";
import { askZh } from "./ui-ask-zh";
import { statesZh } from "./ui-states-zh";
import { identityZh } from "./ui-identity-zh";
import { historyZh } from "./ui-history-zh";
import { shellZh } from "./ui-shell-zh";
import { popsZh } from "./ui-pops-zh";
import { paletteZh } from "./ui-palette-zh";
import { notifyZh } from "./ui-notify-zh";
import { aiZh } from "./ui-ai-zh";
import { machinesZh } from "./ui-machines-zh";
import { whoUsesZh } from "./ui-who-uses-zh";
import { middlewareZh } from "./ui-middleware-zh";
import { membersZh } from "./ui-members-zh";
import { clustersZh } from "./ui-clusters-zh";
import { codeZh } from "./ui-code-zh";
import { githubZh } from "./ui-github-zh";
import { auditZh } from "./ui-audit-zh";
import { aboutZh } from "./ui-about-zh";
import { loginZh } from "./ui-login-zh";
import { accountZh } from "./ui-account-zh";
import { programsZh } from "./ui-programs-zh";
import { kitZh } from "./ui-kit-zh";

export const uiZh = {
  insight: insightZh,
  infra: infraZh,
  platform: platformZh,
  environment: environmentZh,
  capacity: capacityZh,
  resources: resourcesZh,
  ops: opsZh,
  credentials: credentialsZh,
  services: servicesZh,
  conformance: conformanceZh,
  codeSources: codeSourcesZh,
  codeLocate: codeLocateZh,
  podSeries: podSeriesZh,
  profiles: profilesZh,
  logs: logsZh,
  errors: errorsZh,
  incidentPage: incidentPageZh,
  aiApps: aiAppsZh,
  traces: tracesZh,
  slo: sloZh,
  incidents: incidentsZh,
  expected: expectedZh,
  what: whatZh,
  glance: glanceZh,
  incidentList: incidentListZh,
  maintenance: maintenanceZh,
  home: homeZh,
  releaseAfter: releaseAfterZh,
  ask: askZh,
  common: {
    save: "保存",
    cancel: "取消",
    close: "关闭",
    create: "新建",
    delete: "删除",
    edit: "编辑",
    retry: "重试",
    copy: "复制",
    copied: "已复制",
    login: "登录",
    sessionExpired: "登录已过期，需要的内容已上锁。重新登录后回到这一页。",
    working: "正在处理…",
    enabled: "已启用",
    disabled: "已停用",
    unknown: "未知",
    failedPrefix: "没成功：",
    auditNote: "这次操作会记进审计：谁、什么时候、对哪个对象。",
  },
  /** 组件里把几段话连起来用的标点：名字之间、短句之间、句末、两句之间、「名：值」、括号补充 */
  join: { list: "、", comma: "，", clause: "；", stop: "。", sentence: "", colon: "：", paren: "（{text}）" },
  time: {
    ago: { justNow: "刚刚", seconds: "{n} 秒前", minutes: "{n} 分钟前", hours: "{n} 小时前", days: "{n} 天前" },
    span: { minutes: "{n} 分钟", hours: "{n} 小时", days: "{n} 天" },
    /** 从别的页带着一段时间跳过来：这一页按它显示、不跟顶栏 */
    fixedRange: "这一页看的是 {range}（跳过来时带的时间段，不跟顶栏）",
    fixedRangeBack: "回到顶栏的时间范围",
  },
  levels: {
    guest: "访客",
    names: { 0: "成员", 1: "查看者", 2: "运维", 3: "管理员" },
  },
  states: statesZh,
  shell: shellZh,
  history: historyZh,
  identity: identityZh,
  pops: popsZh,
  palette: paletteZh,
  notify: notifyZh,
  ai: aiZh,
  machines: machinesZh,
  middleware: middlewareZh,
  whoUses: whoUsesZh,
  members: membersZh,
  tokenOnce: {
    warning: "令牌只显示这一次，关掉后就再也看不到了。请现在复制、存好。",
    copyFailed: "没复制上，请手动选中令牌复制",
    close: "我已存好，关闭",
  },
  clusters: clustersZh,
  code: codeZh,
  github: githubZh,
  audit: auditZh,
  about: aboutZh,
  login: loginZh,
  account: accountZh,
  programs: programsZh,
  kit: kitZh,
  notFound: {
    title: "没有这个页面",
    desc: "地址可能打错了，或者这个页面已经搬走。",
    home: "回到总览",
  },
  settings: {
    title: "设置",
    sections: {
      notify: { title: "通知", desc: "什么时候发通知、发给谁、怎么发" },
      ai: { title: "AI", desc: "模型、用途和预算，以及 AtlHyper 能做到哪一步" },
      members: { title: "成员与权限", desc: "谁能进来，能看什么、做什么" },
      clusters: { title: "集群", desc: "接入的集群和令牌" },
      code: { title: "代码来源", desc: "每个服务的代码在哪个仓库、线上跑的是哪个提交" },
      audit: { title: "审计", desc: "谁在什么时候做了什么，结果如何" },
      about: { title: "关于", desc: "版本和各组件的状态" },
    },
  },
};
