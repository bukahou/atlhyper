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
  memberDescription: string;
  viewerDescription: string;
  operatorDescription: string;
  adminDescription: string;
  // 权限名称（键 = 后端权限名；后端新增而这里没有的，页面直接显示权限名）
  /** 每项权限都要有文案（缺一项类型检查不过） */
  permissionLabels: Record<Permission, string>;
}

// 集群管理页（集群注册表与 Agent 令牌）翻译
interface ClusterRegistryTranslations {
  // 表头
  clusterId: string;
  displayName: string;
  description: string;
  register: string;
  // 登记 / 编辑弹窗
  registerTitle: string;
  editTitle: string;
  clusterIdFormatHint: string;
  clusterIdMatchHint: string;
  displayNameHint: string;
  descriptionHint: string;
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
  tokenUsageHint: string;
  tokenFor: string;
  // 删除登记确认
  unregisterConfirmTitle: string;
  unregisterConfirmMessage: string;
}

// 服务账号管理页（服务账号与访问令牌）翻译
interface ServiceAccountsTranslations {
  empty: string;
  emptyHint: string;
  // 账号卡片
  name: string;
  displayName: string;
  role: string;
  issueToken: string;
  tokenLimitReached: string;
  noTokens: string;
  tokenName: string;
  tokenNeverExpires: string;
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
  // 签发弹窗
  issueTitle: string;
  issueFor: string;
  tokenNameHint: string;
  expiry: string;
  expiryNever: string;
  expiryDays: string;
  expiryDaysHint: string;
  tokenUsageHint: string;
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
  statuses: {
    pending: string;
    running: string;
    success: string;
    failed: string;
    timeout: string;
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
  // 严重度
  severityLevel: {
    low: string;
    medium: string;
    high: string;
    critical: string;
  };

  // 事件详情弹窗（结论、证据、下一步、成员、时间线）：文案量大，单放在 i18n-incident.ts
  detail: IncidentDetailTranslations;
  // 拓扑归并：列表按组折叠、详情的源头与影响范围
  grouping: IncidentGroupingTranslations;

  // AI 增强
  ai: {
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
  withheld: string;
  targetReplaced: string;
  targetChanged: string;
  writeUnverified: string;
  ownWorkload: string;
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
