/**
 * 查询键工厂 —— 管理与设置（用户 / 审计 / 指令历史 / 集群注册表 / AI 设置 / 通知 / GitHub）
 *
 * 约定同 keys.ts。
 */
import type { NotifyAlertListParams, NotifyDeliveryListParams } from "@/api/notify";
import type { NotifySilenceState } from "@/types/notify";

/** 指令历史的筛选条件 + 分页 */
export interface CommandHistoryFilter {
  source: string;
  status: string;
  action: string;
  search: string;
  limit: number;
  offset: number;
}

/** 审计列表的筛选与分页（undefined = 不筛） */
export interface AuditPageFilter {
  kind?: "operation" | "read";
  success?: boolean;
  since?: string;
  limit: number;
  offset: number;
}

export const adminKeys = {
  permissionTable: () => ["admin", "permission-table"] as const,
  users: () => ["admin", "users"] as const,
  /** 待批准的人与预先批准的邮箱 */
  admissions: () => ["admin", "admissions"] as const,
  auditLogs: () => ["admin", "audit-logs"] as const,
  /** 审计的一页（新界面：筛选与分页在后端） */
  auditPage: (filter: AuditPageFilter) => ["admin", "audit-logs", "page", filter] as const,
  /** 一条指令的执行结果（审计展开时取） */
  commandStatus: (commandId: string) => ["admin", "command-status", commandId] as const,
  /** 关于：版本与各部分状态 */
  about: () => ["admin", "about"] as const,
  commandHistory: (clusterId: string, filter: CommandHistoryFilter) =>
    ["admin", "command-history", { clusterId, ...filter }] as const,
  /** 集群注册表：已登记的集群 + 正在上报但未登记的集群 */
  clusterRegistry: () => ["admin", "cluster-registry"] as const,
  /** 一个集群的入口路径（设置 → 集群）：自动推的一段 + 声明的清单 */
  entryPath: (clusterId: string) => ["admin", "entry-path", { clusterId }] as const,
  /** 服务账号（连同令牌元数据与业务参数） */
  serviceAccounts: () => ["admin", "service-accounts"] as const,
};

export const aiSettingsKeys = {
  /** Provider 列表（连同可选模型与全局设置，接口一次返回） */
  providers: () => ["ai-settings", "providers"] as const,
  roles: () => ["ai-settings", "roles"] as const,
  budgets: () => ["ai-settings", "budgets"] as const,
  /** AtlHyper 能做到哪一步（档位、白名单、限制） */
  autonomy: () => ["ai-settings", "autonomy"] as const,
  /** 后台调查与复盘的写作语言 */
  writingLanguage: () => ["ai-settings", "writing-language"] as const,
  /** AI 对话是否可用（有没有给 chat 角色分配 Provider） */
  /** 某个角色的全部调用记录（不分页数）。只用来按前缀匹配 */
  usageReports: (role: string) => ["ai-settings", "usage-reports", { role }] as const,
};

export const notifyKeys = {
  /** 整个通知域的前缀：页头的手动刷新按它匹配 */
  all: ["notify"] as const,
  policy: () => ["notify", "policy"] as const,
  alerts: (filter: NotifyAlertListParams) => ["notify", "alerts", { ...filter }] as const,
  deliveries: (filter: NotifyDeliveryListParams) => ["notify", "deliveries", { ...filter }] as const,
  /** 一条发送记录发出去的消息（发出去之后不再变） */
  deliveryMessage: (id: number) => ["notify", "delivery-message", id] as const,
  receivers: () => ["notify", "receivers"] as const,
  /** 全局发件设置（单行） */
  smtp: () => ["notify", "smtp"] as const,
  rules: () => ["notify", "rules"] as const,
  /** 全部静默列表查询的前缀（不分状态）。只用来按前缀失效 */
  silenceLists: ["notify", "silences"] as const,
  silences: (state: NotifySilenceState) => ["notify", "silences", { state }] as const,
  /** 某个集群的告警条件（带「现在」一列） */
  conditions: (clusterId: string) => ["notify", "conditions", { clusterId }] as const,
  detectors: () => ["notify", "detectors"] as const,
  maintenanceWindows: () => ["notify", "maintenance-windows"] as const,
};

export const githubKeys = {
  all: ["github"] as const,
  connection: () => ["github", "connection"] as const,
  repos: () => ["github", "repos"] as const,
};

export const codeSourceKeys = {
  all: ["code-sources"] as const,
  list: (clusterId: string) => ["code-sources", "list", clusterId] as const,
  detail: (clusterId: string, namespace: string, name: string, env: string) => ["code-sources", "detail", clusterId, namespace, name, env] as const,
};

/** 外部程序的连接（本人的）；userId 进键：换了账号就是另一份 */
export const programKeys = {
  all: ["programs"] as const,
  own: (userId: number) => ["programs", "own", userId] as const,
  connect: (request: string, userId: number) => ["programs-connect", request, userId] as const,
};
