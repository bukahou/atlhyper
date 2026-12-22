import type { UiTranslations } from "./i18n-ui";
/**
 * 国际化类型定义
 */

import type { Language } from "./common";
import type { Permission } from "./auth";
import type { NotificationsTranslations } from "./i18n-notify";
import type { IncidentDetailTranslations, IncidentGroupingTranslations } from "./i18n-incident";

// Roles 页面翻译
interface RolesTranslations {
  pageDescription: string;
  // 角色（名称 + 描述，按等级 0-3）
  memberName: string;
  memberDescription: string;
  viewerDescription: string;
  operatorDescription: string;
  adminDescription: string;
  // 权限表
  permissionMatrix: string;
  permissionMatrixDescription: string;
  permissionColumn: string;
  granted: string;
  notGranted: string;
  loadFailed: string;
  // 分组：按授予等级（0-3）
  tierMember: string;
  tierViewer: string;
  tierOperator: string;
  tierAdmin: string;
  // 权限名称（键 = 后端权限名；后端新增而这里没有的，页面直接显示权限名）
  /** 每项权限都要有文案（缺一项类型检查不过） */
  permissionLabels: Record<Permission, string>;
}

// 集群管理页（集群注册表与 Agent 令牌）翻译
interface ClusterRegistryTranslations {
  pageDescription: string;
  demoHint: string;
  // 表头
  clusterId: string;
  displayName: string;
  description: string;
  status: string;
  lastSeen: string;
  registration: string;
  token: string;
  agentAuth: string;
  // 单元格
  statusOnline: string;
  statusOffline: string;
  statusNever: string;
  neverReported: string;
  registered: string;
  unregistered: string;
  unregisteredHint: string;
  tokenNotIssued: string;
  tokenIssuedAt: string;
  agentAuthenticated: string;
  agentUnauthenticated: string;
  // 操作
  registerCluster: string;
  register: string;
  editProfile: string;
  issueToken: string;
  rotateToken: string;
  unregister: string;
  empty: string;
  emptyHint: string;
  // 登记 / 编辑弹窗
  registerTitle: string;
  editTitle: string;
  clusterIdFormatHint: string;
  clusterIdMatchHint: string;
  displayNameHint: string;
  descriptionHint: string;
  registering: string;
  saving: string;
  // 操作结果
  registeredToast: string;
  updatedToast: string;
  unregisteredToast: string;
  errors: {
    idLength: string;
    idCharset: string;
    nameRequired: string;
    nameTooLong: string;
    descriptionTooLong: string;
    controlCharacter: string;
    alreadyRegistered: string;
    notRegistered: string;
    invalidInput: string;
    unknown: string;
  };
  // 轮换确认
  rotateConfirmTitle: string;
  rotateConfirmMessage: string;
  // 令牌一次性显示弹窗
  tokenDialogTitle: string;
  tokenOnceWarning: string;
  tokenUsageHint: string;
  tokenFor: string;
  copyToken: string;
  tokenCopied: string;
  tokenCopyFailed: string;
  tokenDialogClose: string;
  // 删除登记确认
  unregisterConfirmTitle: string;
  unregisterConfirmMessage: string;
}

// 服务账号管理页（服务账号与访问令牌）翻译
interface ServiceAccountsTranslations {
  pageDescription: string;
  demoHint: string;
  createAccount: string;
  create: string;
  empty: string;
  emptyHint: string;
  // 账号卡片
  name: string;
  displayName: string;
  role: string;
  enabled: string;
  disabled: string;
  createdAt: string;
  lastUsed: string;
  neverUsed: string;
  editAccount: string;
  deleteAccount: string;
  issueToken: string;
  tokenLimitReached: string;
  // 令牌表
  tokens: string;
  noTokens: string;
  tokenName: string;
  tokenPrefix: string;
  tokenStatus: string;
  tokenCreated: string;
  tokenExpires: string;
  tokenNeverExpires: string;
  tokenLastUsed: string;
  tokenRevokedAt: string;
  statusActive: string;
  statusExpired: string;
  statusRevoked: string;
  revokeToken: string;
  // 新建 / 编辑弹窗
  createTitle: string;
  editTitle: string;
  nameHint: string;
  displayNameHint: string;
  roleHint: string;
  enabledLabel: string;
  enabledHint: string;
  creating: string;
  saving: string;
  // 签发弹窗
  issueTitle: string;
  issueFor: string;
  tokenNameHint: string;
  expiry: string;
  expiryNever: string;
  expiryDays: string;
  expiryDaysHint: string;
  issuing: string;
  // 令牌一次性显示
  tokenDialogTitle: string;
  tokenOnceWarning: string;
  tokenUsageHint: string;
  copyToken: string;
  tokenCopied: string;
  tokenCopyFailed: string;
  tokenDialogClose: string;
  // 确认
  deleteConfirmTitle: string;
  deleteConfirmMessage: string;
  revokeConfirmTitle: string;
  revokeConfirmMessage: string;
  // 操作结果
  createdToast: string;
  updatedToast: string;
  deletedToast: string;
  revokedToast: string;
  errors: {
    nameLength: string;
    nameCharset: string;
    displayNameTooLong: string;
    controlCharacter: string;
    tokenNameRequired: string;
    tokenNameTooLong: string;
    expiryRange: string;
    nameTaken: string;
    tokenLimitReached: string;
    notFound: string;
    invalidInput: string;
    unknown: string;
  };
}

// Notifications 页面翻译：文案量大，单放在 i18n-notify.ts
export type { NotificationsTranslations } from "./i18n-notify";

// Commands 页面翻译
interface CommandsTranslations {
  pageDescription: string;
  searchPlaceholder: string;
  allSources: string;
  allStatus: string;
  allActions: string;
  source: string;
  target: string;
  params: string;
  result: string;
  duration: string;
  noCommands: string;
  viewDetails: string;
  commandId: string;
  errorMessage: string;
  createdAt: string;
  startedAt: string;
  finishedAt: string;
  sources: {
    web: string;
    ai: string;
  };
  statuses: {
    pending: string;
    running: string;
    success: string;
    failed: string;
    timeout: string;
  };
  actions: {
    restart: string;
    scale: string;
    delete_pod: string;
    cordon: string;
    uncordon: string;
    update_image: string;
  };
  /** 写操作下发后指令执行失败（{error} 为 Agent 回报的原因） */
  outcomeFailed: string;
  /** 等到上限指令仍未结束 */
  outcomeStillRunning: string;
  outcomeUnknown: string;
}

// AI Settings 页面翻译
/** 旧设置页留下、仍在用的几句（失败提示） */
interface AISettingsPageTranslations {
  saveFailed: string;
  deleteFailed: string;
  budgetSaveFailed: string;
}

// AI Chat 页面翻译
/** 旧对话页留下、仍在用的部分：对话流没有正常完成时的提示 */
interface AIChatPageTranslations {
  /** 对话流没有正常完成时的提示（{status} / {message} 为占位） */
  streamErrors: {
    unauthorized: string;
    forbidden: string;
    rateLimited: string;
    httpError: string;
    serverError: string;
    malformed: string;
    interrupted: string;
    network: string;
  };
}

// AIOps 翻译
interface AIOpsTranslations {
  // 页面标题
  riskDashboard: string;
  incidents: string;
  topology: string;
  pageDescription: string;

  // 风险等级
  riskLevel: {
    healthy: string;
    low: string;
    medium: string;
    high: string;
    critical: string;
  };

  // 风险仪表盘
  clusterRisk: string;
  riskScore: string;
  riskTrend: string;
  topRiskEntities: string;
  anomalyCount: string;
  totalEntities: string;

  // 实体风险
  entityKey: string;
  entityType: string;
  rLocal: string;
  rFinal: string;
  riskLevelLabel: string;
  firstAnomaly: string;
  noAnomaly: string;
  noAnomalyDetail: string;
  depTrace: string;
  depUpstream: string;
  depDownstream: string;
  depNone: string;
  patternTitle: string;
  patternRecur: string;
  patternAvgDuration: string;
  patternLast: string;
  patternFirst: string;
  metricName: string;
  currentValue: string;
  baseline: string;
  baselineTitle: string;
  baselineDesc: string;
  baselineLearning: string;
  baselineReady: string;
  baselineNormal: string;
  baselineFluctuation: string;
  baselineSamples: string;
  baselineStable: string;
  baselineUnavailable: string;
  baselineLoadFailed: string;
  deviation: string;
  isAnomaly: string;
  absoluteBreach: string;
  absoluteBreachHint: string;

  // 事件
  incidentId: string;
  incidentState: string;
  severity: string;
  /** 事件列表里主体下方那一行：风险最高的成员（不是分析出来的原因） */
  leadMember: string;
  peakRisk: string;
  startedAt: string;
  resolvedAt: string;
  duration: string;
  recurrence: string;
  timeline: string;
  role: string;

  // 事件的主体与成员（事件按主体收敛：同一工作负载的 Pod 归到一个事件）
  subject: string;
  subjectTypeLabel: {
    pod: string;
    node: string;
    service: string;
    ingress: string;
    deployment: string;
    statefulset: string;
    daemonset: string;
    job: string;
    cronjob: string;
  };
  memberEntities: string;
  noMemberEntities: string;
  escalatedAt: string;
  notEscalated: string;
  closeReason: string;
  closeReasonLabel: {
    open: string;
    recovered: string;
    stale: string;
  };
  closeReasonStaleHint: string;

  // 事件状态
  state: {
    warning: string;
    incident: string;
    recovery: string;
    stable: string;
  };

  // 严重度
  severityLevel: {
    low: string;
    medium: string;
    high: string;
    critical: string;
  };
  severityDesc: {
    low: string;
    medium: string;
    high: string;
    critical: string;
  };
  incidentStateTooltip: string;
  severityTooltip: string;

  // 统计
  stats: {
    total: string;
    active: string;
    mttr: string;
    recurrenceRate: string;
    bySeverity: string;
    topRootCauses: string;
  };

  // 事件详情弹窗（结论、证据、下一步、成员、时间线）：文案量大，单放在 i18n-incident.ts
  detail: IncidentDetailTranslations;
  // 拓扑归并：列表按组折叠、详情的源头与影响范围
  grouping: IncidentGroupingTranslations;

  // 拓扑图
  dependencyGraph: string;
  nodeDetail: string;
  upstream: string;
  downstream: string;
  causalTree: string;
  propagation: string;
  selectNode: string;
  viewService: string;
  viewAnomaly: string;
  viewFull: string;
  noAnomalies: string;
  // topology legend
  nodeTypeService: string;
  nodeTypeIngress: string;
  nodeTypePod: string;
  nodeTypeNode: string;
  legendHealthy: string;
  legendWarning: string;
  legendCritical: string;
  pauseAutoRefresh: string;
  resumeAutoRefresh: string;

  // 通用
  noData: string;
  loading: string;
  autoRefresh: string;
  lastUpdate: string;
  loadFailed: string;
  retry: string;
  minutesAgo: string;
  hoursAgo: string;
  justNow: string;
  minutes: string;

  // AI 增强
  ai: {
    analyze: string;
    analyzing: string;
    analysisFailed: string;
    // 按后端错误码给出可操作的提示（gateway/handler/aiops/ai_error.go）
    errorRoleUnassigned: string;
    errorBudgetExhausted: string;
    /** 额度用完、带了详情时：{role} {period} {time} */
    budgetExhausted: string;
    budgetPeriods: Record<string, string>;
    errorConfig: string;
    errorAuth: string;
    errorRateLimited: string;
    errorUnreachable: string;
    errorInterrupted: string;
    errorRefused: string;
    errorUpstream: string;
    errorBadRequest: string;
    errorNoReport: string;
    errorReportRejected: string;
    errorCooldown: string;
    errorBackgroundBusy: string;
    errorOutputTruncated: string;
    errorInputBudget: string;
    errorTimeout: string;
    analysisInterrupted: string;
    summary: string;
    rootCauseAnalysis: string;
    recommendations: string;
    similarIncidents: string;
    priority: string;
    action: string;
    reason: string;
    impact: string;
    noSimilar: string;
    generatedAt: string;
    regenerate: string;
    // AI 报告
    aiReports: string;
    noReports: string;
    generateAnalysis: string;
    reanalyze: string;
    triggerDeepAnalysis: string;
    analysisSubmitted: string;
    analysisInProgress: string;
    fromBackground: string;
    fromAnalysis: string;
    fromManual: string;
    triggerIncidentCreated: string;
    triggerStateChanged: string;
    triggerManual: string;
    triggerStateEscalated: string;
    triggerAutoEscalation: string;
    investigationSteps: string;
    evidenceChain: string;
    round: string;
    toolCalls: string;
    tokens: string;
    duration: string;
    expandSteps: string;
    collapseSteps: string;
    fromCache: string;
  };
}

// GitHub 集成页面翻译（/settings/github）
/** 旧 GitHub 页留下、仍在用的一句 */
interface GitHubPageTranslations {
  saveFailed: string;
}

// 完整翻译结构
/** 观测查询失败的原因（按后端返回的失败类别；见 lib/observe-failure.ts） */
export interface ObserveFailureTranslations {
  notConfigured: string;
  invalidParams: string;
  timeout: string;
  unavailable: string;
  rejected: string;
  forbidden: string;
  notFound: string;
  targetReplaced: string;
  targetChanged: string;
  writeUnverified: string;
  failed: string;
}

export interface Translations {
  observeFailure: ObserveFailureTranslations;
  roles: RolesTranslations;
  clusterRegistry: ClusterRegistryTranslations;
  serviceAccounts: ServiceAccountsTranslations;
  notifications: NotificationsTranslations;
  commands: CommandsTranslations;
  aiSettingsPage: AISettingsPageTranslations;
  aiChatPage: AIChatPageTranslations;
  aiops: AIOpsTranslations;
  githubPage: GitHubPageTranslations;
  /** 界面的文案，见 types/i18n-ui.ts */
  ui: UiTranslations;
}

// 国际化上下文
export interface I18nContextType {
  language: Language;
  setLanguage: (lang: Language) => void;
  t: Translations;
}
