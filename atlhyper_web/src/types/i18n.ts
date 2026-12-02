import type { UiTranslations } from "./i18n-ui";
/**
 * 国际化类型定义
 */

import type { Language } from "./common";
import type { Permission } from "./auth";
import type { NotificationsTranslations } from "./i18n-notify";
import type { IncidentDetailTranslations, IncidentGroupingTranslations } from "./i18n-incident";

// Roles 页面翻译
export interface RolesTranslations {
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
  permissionLabels: Partial<Record<Permission, string>>;
}

// 集群管理页（集群注册表与 Agent 令牌）翻译
export interface ClusterRegistryTranslations {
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
export interface ServiceAccountsTranslations {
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
export interface CommandsTranslations {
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
}

// AI Settings 页面翻译
export interface AISettingsPageTranslations {
  // 页面标题
  pageTitle: string;
  pageDescription: string;
  // 全局设置
  globalSettings: string;
  globalSettingsDesc: string;
  toolTimeout: string;
  toolTimeoutDesc: string;
  seconds: string;
  saveTimeout: string;
  // 提供商列表
  providerList: string;
  addProvider: string;
  addFirstProvider: string;
  noProviders: string;
  // 提供商卡片
  settings: string;
  edit: string;
  delete: string;
  model: string;
  apiKeyConfigured: string;
  /** 卡片上错误说明旁的发生时间，{time} 为本地时间 */
  lastErrorAt: string;
  // 提供商弹窗
  newProvider: string;
  editProvider: string;
  addProviderTitle: string;
  editProviderTitle: string;
  name: string;
  namePlaceholder: string;
  providerName: string;
  providerNamePlaceholder: string;
  provider: string;
  providerType: string;
  selectProvider: string;
  apiKey: string;
  apiKeyPlaceholder: string;
  apiKeyUpdatePlaceholder: string;
  apiKeyHint: string;
  current: string;
  selectModel: string;
  customModel: string;
  customModelPlaceholder: string;
  description: string;
  descriptionPlaceholder: string;
  cancel: string;
  save: string;
  saving: string;
  // Toast 消息
  requiredFields: string;
  apiKeyRequired: string;
  anthropicKeylessHint: string;
  providerUpdated: string;
  providerAdded: string;
  saveFailed: string;
  confirmDelete: string;
  providerDeleted: string;
  deleteFailed: string;
  timeoutSaved: string;
  // 角色总览
  roleOverview: string;
  roleBackground: string;
  roleChat: string;
  roleAnalysis: string;
  roleUnassigned: string;
  // Base URL
  baseUrl: string;
  baseUrlPlaceholder: string;
  baseUrlHint: string;
  // 角色标签
  rolesUpdated: string;
  // 预算配置
  budgetConfig: string;
  budgetConfigDesc: string;
  // 日限额
  dailyInputTokenLimit: string;
  dailyOutputTokenLimit: string;
  dailyCallLimit: string;
  dailyInputTokens: string;
  dailyOutputTokens: string;
  dailyCalls: string;
  // 月限额
  monthlyInputTokenLimit: string;
  monthlyOutputTokenLimit: string;
  monthlyCallLimit: string;
  monthlyInputTokens: string;
  monthlyOutputTokens: string;
  monthlyCalls: string;
  autoTriggerMinSeverity: string;
  autoTriggerMinSeverityDesc: string;
  autoTriggerMode: string;
  autoTriggerModeDesc: string;
  triggerModeAuto: string;
  triggerModeManual: string;
  triggerModeSchedule: string;
  scheduleWindow: string;
  scheduleWindowDesc: string;
  severityCritical: string;
  severityHigh: string;
  severityMedium: string;
  severityLow: string;
  severityOff: string;
  budgetSaved: string;
  budgetSaveFailed: string;
  unlimited: string;
  // 角色互斥
  roleAssignConflict: string;
  roleAssignSuccess: string;
  // 降级 Provider
  fallbackProvider: string;
  noFallback: string;
  // 调用历史
  usageHistory: string;
  usageHistoryDesc: string;
  allRoles: string;
  noReports: string;
  trigger: string;
  inputTokens: string;
  outputTokens: string;
  duration: string;
  loadMore: string;
}

// AI Chat 页面翻译
export interface AIChatPageTranslations {
  // 状态页面
  loading: string;
  checkingConfig: string;
  notConfigured: string;
  notConfiguredDesc: string;
  chatNotAssigned: string;
  chatNotAssignedDesc: string;
  goToSettings: string;
  // 演示模式
  demoMode: string;
  demoModeDesc: string;
  demoModeDescMember: string;
  login: string;
  // 告警分析
  alertAnalysis: string;
  // ChatPanel
  conversationHistory: string;
  executionDetails: string;
  aiAssistant: string;
  aiAssistantDesc: string;
  // 快捷问题
  quickQuestions: {
    podRestart: string;
    nodeResource: string;
    alertEvents: string;
    deploymentStatus: string;
  };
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
  // ChatInput
  chatInput: {
    placeholderStreaming: string;
    placeholderNormal: string;
    stopButton: string;
    /** 停止生成后，显示在已输出内容下方 */
    generationStopped: string;
    sendButton: string;
    disclaimer: string;
  };
  // InspectorPanel
  inspector: {
    title: string;
    clusterContext: string;
    clusterId: string;
    notSelected: string;
    status: string;
    querying: string;
    connected: string;
    currentQuestion: string;
    thinkingRounds: string;
    inProgress: string;
    executedCommands: string;
    commandsUnit: string;
    roundsUnit: string;
    inputTokens: string;
    outputTokens: string;
    totalTokens: string;
    waitingQuestion: string;
    conversationOverview: string;
    conversationRounds: string;
    totalCommands: string;
    totalTokensLabel: string;
    aiCapabilities: string;
    canDo: string;
    cannotDo: string;
    capQueryResources: string;
    capViewLogs: string;
    capViewEvents: string;
    capFilterByLabel: string;
    capNoWrite: string;
    capNoSecrets: string;
    capNoSystemNs: string;
    capNoSensitive: string;
  };
  // Demo mock 数据
  demo: {
    conv1Title: string;
    conv2Title: string;
    msg1User: string;
    msg2Assistant: string;
    msg3User: string;
    msg4Assistant: string;
  };
  // ConversationSidebar
  sidebar: {
    title: string;
    newConversation: string;
    noConversations: string;
    deleteConversation: string;
    today: string;
    yesterday: string;
    past7Days: string;
    past30Days: string;
    older: string;
  };
  // 流里的提示（后端发代码，文案在这里）
  notice: Record<"historyTrimmed" | "toolCallsCapped", string>;
  // ExecutionBlock
  execution: {
    roundLabel: string;
    executing: string;
    commandsUnit: string;
    thinkingRounds: string;
    commandsCount: string;
    completed: string;
    hasFailed: string;
    success: string;
    failed: string;
  };
}

// AIOps 翻译
export interface AIOpsTranslations {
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
  stateDesc: {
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
  causalChain: string;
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
    errorConfig: string;
    errorAuth: string;
    errorRateLimited: string;
    errorUnreachable: string;
    errorInterrupted: string;
    errorRefused: string;
    errorUpstream: string;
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
export interface GitHubPageTranslations {
  pageTitle: string;
  pageDescription: string;
  // 连接状態
  statusConnected: string;
  statusNotConnected: string;
  connectButton: string;
  disconnectButton: string;
  disconnectConfirm: string;
  connectedAs: string;
  // 已授权仓库
  reposSection: string;
  reposCount: string;
  noRepos: string;
  noReposHint: string;
  // 状態
  loadFailed: string;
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
