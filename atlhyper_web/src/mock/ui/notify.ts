/**
 * 设置 · 通知的演示数据（没有 notify.manage 时显示，配横幅）。全部虚构，地址用保留域名。
 */
import type { NotifyDelivery, NotifyPolicy, NotifyReceiver, NotifyRule, NotifySilence, NotifySMTP } from "@/types/notify";

const at = (minutesAgo: number) => new Date(Date.now() - minutesAgo * 60_000).toISOString();

export const demoSMTP: NotifySMTP = {
  host: "smtp.example.com", port: 587, user: "alerts@example.com", tls: true, fromAddress: "alerts@example.com",
  configured: true, passwordConfigured: true, updatedAt: at(60 * 24 * 9),
};

export const demoReceivers: NotifyReceiver[] = [
  { id: 1, name: "值班频道", type: "slack", enabled: true, slack: { webhookConfigured: true }, createdAt: at(60 * 24 * 90), updatedAt: at(60 * 24 * 30) },
  { id: 2, name: "值班邮箱", type: "email", enabled: true, email: { toAddresses: ["oncall@example.com"] }, createdAt: at(60 * 24 * 90), updatedAt: at(60 * 24 * 30) },
  { id: 3, name: "周报", type: "email", enabled: false, email: { toAddresses: ["team@example.com"] }, createdAt: at(60 * 24 * 20), updatedAt: at(60 * 24 * 20) },
];

export const demoRules: NotifyRule[] = [
  { id: 1, position: 1, name: "严重的发给所有人", enabled: true, clusterIds: [], sources: [], minSeverity: "critical", receiverIds: [1, 2], groupWaitSeconds: null, groupIntervalSeconds: null, repeatIntervalSeconds: 1800, createdAt: at(60 * 24 * 60), updatedAt: at(60 * 24 * 2) },
  { id: 2, position: 2, name: "K8s 事件只发频道", enabled: true, clusterIds: [], sources: ["k8s_event"], minSeverity: "high", receiverIds: [1], groupWaitSeconds: null, groupIntervalSeconds: null, repeatIntervalSeconds: 7200, createdAt: at(60 * 24 * 60), updatedAt: at(60 * 24 * 60) },
  { id: 3, position: 3, name: "其余", enabled: true, clusterIds: [], sources: [], minSeverity: "medium", receiverIds: [1], groupWaitSeconds: null, groupIntervalSeconds: null, repeatIntervalSeconds: null, createdAt: at(60 * 24 * 60), updatedAt: at(60 * 24 * 60) },
];

export const demoSilences: NotifySilence[] = [
  { id: 2, clusterId: "demo-east", namespace: "data", subject: "inventory-db", startsAt: at(12), endsAt: new Date(Date.now() + 18 * 60_000).toISOString(), comment: "正在调内存上限", createdBy: "管理员", createdAt: at(12), state: "active" },
  { id: 1, clusterId: "demo-east", namespace: "shop", subject: "catalog", startsAt: at(60 * 24 * 5), endsAt: at(60 * 24 * 5 - 30), comment: "发布期间", createdBy: "ops-wang", createdAt: at(60 * 24 * 5), state: "expired" },
];

export const demoDeliveries: NotifyDelivery[] = [
  { id: 4, batchId: "b4", fingerprint: "f1", alertTitle: "checkout 响应变慢", receiverId: 1, receiverName: "值班频道", receiverType: "slack", kind: "escalated", status: "success", attempts: 1, lastError: "", createdAt: at(7), updatedAt: at(7) },
  { id: 3, batchId: "b4", fingerprint: "f1", alertTitle: "checkout 响应变慢", receiverId: 2, receiverName: "值班邮箱", receiverType: "email", kind: "escalated", status: "success", attempts: 1, lastError: "", createdAt: at(7), updatedAt: at(7) },
  { id: 2, batchId: "b3", fingerprint: "f2", alertTitle: "gateway 错误率升高", receiverId: 1, receiverName: "值班频道", receiverType: "slack", kind: "resolved", status: "success", attempts: 1, lastError: "", createdAt: at(60 * 8), updatedAt: at(60 * 8) },
  { id: 1, batchId: "b2", fingerprint: "f2", alertTitle: "gateway 错误率升高", receiverId: 2, receiverName: "值班邮箱", receiverType: "email", kind: "firing", status: "success", attempts: 3, lastError: "", createdAt: at(60 * 8 + 4), updatedAt: at(60 * 8) },
];

export const demoPolicy: NotifyPolicy = {
  incidentAlertsEnabled: true, minSeverity: "medium", notifyResolved: true, warningFlapThreshold: 3,
  groupWaitSeconds: 30, groupIntervalSeconds: 300, repeatIntervalSeconds: 14400, k8sEventAlertsEnabled: false, defaultReceiverIds: [1],
};
