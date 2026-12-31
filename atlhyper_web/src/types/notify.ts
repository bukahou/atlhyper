/**
 * 通知模块的数据类型
 *
 * 字段名与取值以后端响应为准，
 * 前端直接使用后端返回的字段，不做重命名。时间均为 RFC 3339 字符串；「没有」用空串表示。
 */

/** 严重度四档，与 AIOps 事件一致；顺序从低到高 */
import type { components } from "./api.gen";

export type NotifySeverity = "low" | "medium" | "high" | "critical";
export const NOTIFY_SEVERITIES: readonly NotifySeverity[] = ["low", "medium", "high", "critical"];

/** 告警来源：AIOps 事件 / Agent 心跳 / 旧的逐条 K8s Warning 事件 */
export type NotifyAlertSource = "incident" | "heartbeat" | "telemetry" | "k8s_event" | "probe";
export const NOTIFY_ALERT_SOURCES: readonly NotifyAlertSource[] = ["incident", "heartbeat", "telemetry", "k8s_event", "probe"];

// ============================================================
// 通知策略
// ============================================================

/** 全局通知策略（单行）。GET / PUT /api/v2/notify/policy 的 data */
export interface NotifyPolicy {
  incidentAlertsEnabled: boolean;
  /** 低于此严重度的告警不通知 */
  minSeverity: NotifySeverity;
  notifyResolved: boolean;
  /** 警告级事件 24 小时内发生几次才通知；0 = 不通知 */
  warningFlapThreshold: number;
  groupWaitSeconds: number;
  groupIntervalSeconds: number;
  repeatIntervalSeconds: number;
  /** 旧的逐条 K8s 事件告警 */
  k8sEventAlertsEnabled: boolean;
  /** 没有规则命中时发给谁；空 = 全部已启用的接收人 */
  defaultReceiverIds: number[];
  /** 恢复通知发出后多久内又触发算反复（秒）；0 = 不合并 */
  reoccurWindowSeconds: number;
  /** 反复中的恢复通知要稳定多久才发（秒） */
  reoccurSettleSeconds: number;
  /** 「反复出现」至多多久一条（秒） */
  reoccurNoticeIntervalSeconds: number;
}

// ============================================================
// 告警与送达记录
// ============================================================

export type NotifyAlertStatus = "firing" | "resolved";
/** 告警最近一次变化 */
type NotifyAlertKind = "firing" | "escalated" | "recurred" | "flapping" | "resolved" | "reoccurring";

export interface NotifyAlert {
  fingerprint: string;
  source: NotifyAlertSource;
  clusterId: string;
  severity: NotifySeverity;
  status: NotifyAlertStatus;
  kind: NotifyAlertKind;
  title: string;
  summary: string;
  /** 主体键，如 shop/deployment/api；心跳告警没有主体，为空串 */
  subject: string;
  /** 对应的 AIOps 事件号；不是事件来源的告警为空串 */
  incidentId: string;
  startsAt: string;
  /** 仍在持续时为空串 */
  endsAt: string;
  /** 还没发过通知时为空串 */
  lastNotifiedAt: string;
  notifyCount: number;
  /** 被什么抑制，如 "cluster-offline"；没有被抑制为空串 */
  suppressedBy: string;
  /** 命中的静默的 id；没有被静默为 0 */
  silencedBy: number;
}

/** 说明类消息的种类：事件处理过程中的一步（与后端 aiops.ActivityKinds 一一对应） */
type NotifyNoticeKind =
  | "owner_claimed"
  | "owner_handed_off"
  | "owner_released"
  | "plan_auto_executed"
  | "plan_waiting"
  | "plan_succeeded"
  | "plan_failed"
  | "plan_rolled_back"
  | "plan_rollback_failed"
  | "plan_rollback_not_recovered"
  | "plan_rollback_unjudged";

/** 一条送达记录对应的变化；repeat = 重复提醒；说明类消息的指纹是 notice:<编号> */
export type NotifyDeliveryKind = NotifyAlertKind | "repeat" | NotifyNoticeKind;
export type NotifyDeliveryStatus = "pending" | "success" | "failed" | "abandoned" | "no-receiver";
export const NOTIFY_DELIVERY_STATUSES: readonly NotifyDeliveryStatus[] = [
  "pending",
  "success",
  "failed",
  "abandoned",
  "no-receiver",
];

/** 一条发送记录（由 api/openapi.yaml 生成）；接收人删除后记录仍可读，名称与类型随记录保存 */
export type NotifyDelivery = components["schemas"]["NotifyDelivery"];
/** 一条发送记录发出去的消息（标题、正文、格式）；改版前的记录 stored 为 false */
export type NotifyDeliveryMessage = components["schemas"]["NotifyDeliveryMessage"];
/** 失败的类别；没有失败为空串 */
export type NotifyDeliveryErrorKind = NotifyDelivery["errorKind"];

// ============================================================
// 接收人
// ============================================================

export type NotifyReceiverType = "slack" | "email";

/**
 * 邮件接收人的设置：只有收件人。
 * 从哪台服务器、用哪个账号发由全局发件设置决定（见下方 NotifySMTP）。
 */
export interface NotifyEmailRecipients {
  toAddresses: string[];
}

/**
 * 接收人（列表项）。凭据只写不读：Webhook 地址永不返回，只返回「是否已配置」。
 */
/** 一个接收人（由 api/openapi.yaml 生成）：不含凭据；lastDelivery 是最近一次发给它的结果 */
export type NotifyReceiver = components["schemas"]["NotifyReceiver"];

/**
 * 新建 / 修改接收人的请求体。
 *
 * ⛔ webhookUrl 是凭据明文：只在发请求的那一刻存在，不得放进查询缓存。
 * 修改时留空 = 保持原值。邮件接收人没有凭据。
 */
export type NotifyReceiverBody =
  | { name: string; type: "slack"; enabled: boolean; slack: { webhookUrl: string } }
  | { name: string; type: "email"; enabled: boolean; email: NotifyEmailRecipients };

// ============================================================
// 全局发件设置（邮件接收人共用）
// ============================================================

/** 发件设置里可以读回、可以留存的部分（不含密码） */
export interface NotifySMTPSettings {
  host: string;
  port: number;
  user: string;
  tls: boolean;
  /** 空 = 使用 user 作为发件地址 */
  fromAddress: string;
}

/** GET / PUT /api/v2/notify/smtp 的 data。密码只写不读，只返回「是否已配置」 */
export interface NotifySMTP extends NotifySMTPSettings {
  /** 主机、端口、账号、密码都已配置 */
  configured: boolean;
  /** 由部署配置给（MASTER_SMTP_*）：只能看，user 为空串 */
  fromDeployment: boolean;
  passwordConfigured: boolean;
  /** 从没保存过、由部署配置给的 = null（与本文件「没有用空串」的约定不同，以接口契约为准） */
  updatedAt: string | null;
  /** 最近给成员寄的信（验证码、邮箱被改了的通知）寄成没有，新的在前 */
  accountMails: AccountMail[];
}

export type AccountMail = components["schemas"]["AccountMail"];

/**
 * PUT /api/v2/notify/smtp 的请求体。
 *
 * ⛔ password 是凭据明文：只在发请求的那一刻存在，不得放进查询缓存。
 * 留空 = 保持原值；第一次保存必须填写（否则后端 400）。
 */
export interface NotifySMTPBody extends NotifySMTPSettings {
  password: string;
}

// ============================================================
// 路由规则
// ============================================================

/** 规则里可以编辑的部分（POST / PUT 的请求体） */
export interface NotifyRuleBody {
  name: string;
  enabled: boolean;
  /** 空 = 全部集群 */
  clusterIds: string[];
  /** 空 = 全部来源 */
  sources: NotifyAlertSource[];
  minSeverity: NotifySeverity;
  receiverIds: number[];
  /** 三个时间参数为 null 时用策略里的全局值 */
  groupWaitSeconds: number | null;
  groupIntervalSeconds: number | null;
  repeatIntervalSeconds: number | null;
}

/** 接收人的简要信息 */
export interface NotifyReceiverRef {
  id: number;
  name: string;
  type: NotifyReceiverType;
  enabled: boolean;
}

export interface NotifyRule extends NotifyRuleBody {
  id: number;
  /** 这些接收人的名字与类型（后端补上，直接显示）；已删除的在 missingReceiverIds */
  receivers: NotifyReceiverRef[];
  missingReceiverIds: number[];
  /** 存下的内容读不出来：现在不用这条，重新保存一次就好；这时 clusterIds、sources、receiverIds 空着不是「全部」 */
  unreadable: boolean;
  /** 匹配顺序：从小到大，第一条命中的生效 */
  position: number;
  createdAt: string;
  updatedAt: string;
}

/** 试匹配的输入：假想一条告警 */
export interface NotifyRuleMatchRequest {
  clusterId: string;
  source: NotifyAlertSource;
  severity: NotifySeverity;
}

export interface NotifyRuleMatchResult {
  /** null = 没有规则命中，走默认策略 */
  matchedRule: { id: number; name: string } | null;
  receivers: NotifyReceiverRef[];
  /** 默认策略下严重度不到 minSeverity，不会发送 */
  belowMinSeverity: boolean;
}

// ============================================================
// 静默
// ============================================================

/** pending = 未开始，active = 生效中，expired = 已过期 */
export type NotifySilenceState = "pending" | "active" | "expired";

/** 新建静默的请求体。三个范围条件留空 = 不限 */
export interface NotifySilenceBody {
  clusterId: string;
  namespace: string;
  /** 填了则精确匹配主体键 */
  subject: string;
  startsAt: string;
  endsAt: string;
  comment: string;
}

export interface NotifySilence extends NotifySilenceBody {
  id: number;
  createdBy: string;
  createdAt: string;
  state: NotifySilenceState;
}
