/** 设置各页。与时间无关的内容直接用演示数据（src/mock），相对现在的另写一份按固定时刻算的 */
import { mockAutonomy, mockBudgets, mockProviderList, mockWritingLanguage } from "@/mock/ai-settings/data";
import { MOCK_CODE_SOURCES } from "@/mock/code/data";
import { MOCK_ENTRY_PATH } from "@/mock/entry-path/data";
import { MOCK_AUTHORIZED_REPOS } from "@/mock/github/data";
import { MOCK_CONDITIONS } from "@/mock/notify/conditions";
import { MOCK_DETECTORS } from "@/mock/notify/detectors";
import { MOCK_NOTIFY_OUTLINE, MOCK_NOTIFY_POLICY, MOCK_NOTIFY_RECEIVERS, MOCK_NOTIFY_RULES, MOCK_NOTIFY_SMTP } from "@/mock/notify/routing";
import type { Handlers, Schemas } from "../support/routes";
import { admin, CLUSTER } from "./session";
import { ago, DAY, HOUR, MINUTE } from "./time";

const everywhere = { clusterId: "", namespace: "", subject: "" };

export const maintenanceLimits: Schemas["MaintenanceWindowLimits"] = { maxWindows: 50, maxDurationMinutes: 10080, maxNameLength: 80 };

export const maintenanceWindows: Schemas["MaintenanceWindow"][] = [
  { id: 2, name: "Storage network maintenance", ...everywhere, namespace: "shop", kind: "once", startsAt: ago(18 * MINUTE), endsAt: ago(-42 * MINUTE), weekdays: [], startTime: null, durationMinutes: null, timeZone: null, enabled: true, state: "active", occurrence: { startsAt: ago(18 * MINUTE), endsAt: ago(-42 * MINUTE) }, createdBy: "admin", createdAt: ago(DAY), updatedAt: ago(DAY) },
  { id: 1, name: "Weekly router reboot", ...everywhere, kind: "weekly", startsAt: null, endsAt: null, weekdays: [1], startTime: "07:00", durationMinutes: 20, timeZone: "Asia/Tokyo", enabled: true, state: "upcoming", occurrence: { startsAt: ago(-7 * DAY + 5 * HOUR), endsAt: ago(-7 * DAY + 5 * HOUR - 20 * MINUTE) }, createdBy: "admin", createdAt: ago(20 * DAY), updatedAt: ago(20 * DAY) },
];

const silence = (id: number, state: Schemas["NotifySilence"]["state"], from: number, to: number, comment: string): Schemas["NotifySilence"] => ({ id, clusterId: CLUSTER, namespace: "data", subject: "data/statefulset/orders-db", startsAt: ago(from), endsAt: ago(to), comment, createdBy: "admin", createdAt: ago(from + 300), state });
const silences = [silence(1, "active", 40 * MINUTE, -80 * MINUTE, "Database upgrade"), silence(2, "pending", -20 * HOUR, -24 * HOUR, "Node pool replacement"), silence(3, "expired", 3 * DAY, 3 * DAY - 2 * HOUR, "Load test")];

const delivery = (id: number, kind: Schemas["NotifyDelivery"]["kind"], status: Schemas["NotifyDelivery"]["status"], over: Partial<Schemas["NotifyDelivery"]> = {}): Schemas["NotifyDelivery"] => ({
  id, batchId: `batch-${id}`, fingerprint: "incident:inc-1001", alertTitle: "checkout is slow", title: { code: "incident_problem", params: { type: "service", target: "shop/checkout", signal: "apm_latency", cause: "" } }, what: { kind: "slow", signal: "apm_latency", reason: "", host: "", number: { unit: "ms", now: 1240, usual: 230, bound: "most", since: null, times: 0 }, operation: null, onlyOperation: false, replicas: null, services: [], behind: null, memory: null, condition: null, days: 0, at: ago(HOUR) }, receiverId: 1, receiverName: "On-call channel", receiverType: "slack", kind, status, attempts: 1, lastError: "", errorKind: "", incidentId: "inc-1001", reoccurrences: null, createdAt: ago(id * 7 * MINUTE), updatedAt: ago(id * 7 * MINUTE), ...over,
});

/** 演示数据里的条件名是中文；这里换成英文，日文界面里剩下的中文就都是漏翻的 */
const conditionNames = ["Checkout error rate", "Database memory near its limit", "Node too hot"];

const codeSource = MOCK_CODE_SOURCES.data[1];

const audit = (id: number, over: Partial<Schemas["AuditLog"]>): Schemas["AuditLog"] => ({ id, timestamp: ago(id * 11 * MINUTE), userId: 1, username: "admin", role: 3, source: "web", action: "execute", resource: "deployment", method: "POST", path: "/api/v2/ops/deployments/restart", status: 200, success: true, ip: "192.0.2.44", durationMs: 120, target: { kind: "deployment", namespace: "shop", name: "checkout" }, ...over });

/** 能对一行做的几件，次序同后端 */
const ACTIONS: Record<"self" | "admin" | "member" | "external" | "waiting" | "disabled", Schemas["MemberAction"][]> = {
  self: ["change_role"],
  admin: ["change_role", "disable", "end_logins", "delete"],
  member: ["change_role", "disable", "change_email", "reregister", "end_logins", "delete"],
  external: ["change_role", "disable", "change_email", "reregister", "end_logins", "delete"],
  waiting: ["change_role", "disable", "change_email", "delete", "setup_code"],
  disabled: ["change_role", "enable", "change_email", "reregister", "delete"],
};

/** 名单上的一行；不给 registeredAt: undefined 时是注册过的 */
export const member = (id: number, name: string, email: string, role: Schemas["UserLevel"], can: keyof typeof ACTIONS, over: Partial<Schemas["UserListItem"]> = {}): Schemas["UserListItem"] => ({
  id, name, username: "", displayName: name, email, role, status: 1, createdAt: ago(90 * DAY), addedBy: "Admin", registeredAt: ago(80 * DAY), kind: "local", lastLoginAt: ago(id * HOUR), lastActiveAdmin: false, actions: ACTIONS[can], ...over,
});

export const memberList = (data: Schemas["UserListItem"][], over: Partial<Schemas["UserListResponse"]> = {}): Schemas["UserListResponse"] => ({
  message: "ok", data, onlyExternalAdmins: false, assignableRoles: [1, 2, 3], defaultRole: 1, maxPerAdd: 50, ...over,
});

/** 登录着的管理员、没有邮箱的老管理员、各种注册过的、锁着的、停用的、还没注册的 */
export const members: Schemas["UserListItem"][] = [
  member(1, admin.name, admin.email, 3, "self", { username: admin.username, addedBy: undefined }),
  member(2, "Ops Lead", "ops-lead@example.com", 2, "member"),
  member(3, "SRE Viewer (google)", "sre.viewer.with.a.rather.long.address@example.com", 1, "external", { displayName: "SRE Viewer", kind: "social", upstream: "google" }),
  member(4, "Former Intern (google)", "former.intern@example.com", 1, "disabled", { displayName: "Former Intern", kind: "social", upstream: "google", status: 0, lastLoginAt: ago(8 * DAY) }),
  member(5, "Night Shift", "night.shift@example.com", 2, "member", { lockedUntil: ago(-25 * MINUTE), actions: [...ACTIONS.member.slice(0, 5), "unlock", "delete"] }),
  member(6, "new.colleague@example.com", "new.colleague@example.com", 1, "waiting", { displayName: "", createdAt: ago(2 * HOUR), registeredAt: undefined, lastLoginAt: undefined }),
  member(7, "fallback", "", 3, "admin", { username: "fallback", displayName: "", addedBy: undefined }),
];

export const settingsData = {
  "GET /api/v2/notify/receivers": { message: "ok", data: MOCK_NOTIFY_RECEIVERS, total: MOCK_NOTIFY_RECEIVERS.length },
  "GET /api/v2/notify/smtp": { message: "ok", data: MOCK_NOTIFY_SMTP },
  "GET /api/v2/notify/rules": { message: "ok", data: MOCK_NOTIFY_RULES, total: MOCK_NOTIFY_RULES.length },
  "GET /api/v2/notify/conditions": { ...MOCK_CONDITIONS, conditions: MOCK_CONDITIONS.conditions.map((c, i) => ({ ...c, name: conditionNames[i] })) },
  "GET /api/v2/notify/detectors": MOCK_DETECTORS,
  "GET /api/v2/notify/silences": ({ query }) => { const data = silences.filter((s) => s.state === query.get("state")); return { message: "ok", data, total: data.length }; },
  "GET /api/v2/maintenance-windows": { message: "ok", data: maintenanceWindows, total: maintenanceWindows.length, limits: maintenanceLimits },
  "GET /api/v2/notify/deliveries": { message: "ok", data: [delivery(1, "firing", "success"), delivery(2, "escalated", "abandoned", { receiverId: 2, receiverName: "Ops mail", receiverType: "email", attempts: 4, lastError: "dial tcp smtp.example.com:587: i/o timeout", errorKind: "timeout" }), delivery(3, "resolved", "no-receiver", { errorKind: "silenced", receiverId: 0, receiverName: "", receiverType: "" })], total: 3 },
  "GET /api/v2/notify/outline": { message: "ok", data: MOCK_NOTIFY_OUTLINE },
  "GET /api/v2/notify/policy": { message: "ok", data: MOCK_NOTIFY_POLICY },
  "GET /api/v2/ai/autonomy": mockAutonomy,
  "GET /api/v2/ai/budgets": { message: "ok", data: mockBudgets },
  "GET /api/v2/ai/providers": mockProviderList,
  "GET /api/v2/ai/writing-language": mockWritingLanguage,
  "GET /api/v2/user/list": memberList(members),
  "GET /api/v2/admin/service-accounts": {
    message: "ok", total: 2, limits: { assignableRoles: [0, 1, 2], maxActiveTokens: 10, maxExpiresInDays: 3650, defaultExpiresInDays: 90 },
    data: [
      { id: 1, name: "ci-pipeline", displayName: "CI pipeline", role: 1, enabled: true, createdAt: ago(60 * DAY), lastUsedAt: ago(HOUR), canIssueToken: true, tokens: [{ id: 4, name: "deploy", tokenPrefix: "atlp_Abc", status: "active", createdBy: "admin", createdAt: ago(10 * DAY), expiresAt: ago(-80 * DAY), lastUsedAt: ago(HOUR), revokedAt: "" }] },
      { id: 2, name: "nightly-report", displayName: "", role: 0, enabled: false, createdAt: ago(90 * DAY), lastUsedAt: "", canIssueToken: true, tokens: [] },
    ],
  },
  "GET /api/v2/admin/clusters": {
    message: "ok", total: 2,
    data: [
      { clusterId: CLUSTER, name: "Demo", description: "Shop and data services", registered: true, tokenIssued: true, tokenPrefix: "atlk_Abc", tokenIssuedAt: ago(60 * DAY), status: "online", lastSeen: ago(5), agentVersion: "v1.5.0-abc1234", authenticated: true, nodeCount: 3, podCount: 42, agentProtocolVersion: 1, agentProtocolRejection: null },
      { clusterId: "staging", name: "", description: "", registered: true, tokenIssued: false, tokenPrefix: "", tokenIssuedAt: "", status: "never", lastSeen: "", agentVersion: "", authenticated: false, nodeCount: null, podCount: null, agentProtocolVersion: null, agentProtocolRejection: null },
    ],
  },
  "GET /api/v2/admin/clusters/{clusterId}/entry-path": ({ params }) => ({ message: "ok", data: { ...MOCK_ENTRY_PATH, clusterId: params.clusterId } }),
  "GET /api/v2/code/sources": MOCK_CODE_SOURCES,
  "GET /api/v2/code/sources/{namespace}/{name}": {
    source: codeSource, k8sNamespace: "shop", workload: "Deployment/checkout",
    pods: [{ pod: "checkout-7d9f8b6c5-x2k4j", k8sNamespace: "shop", workload: "Deployment/checkout", container: "checkout", containerBasis: "single", containers: ["checkout"], image: "registry.example.com/example-org/checkout:3.5.6-abc1234", digest: "sha256:0000", platform: "linux/amd64", revision: "0000000000000000000000000000000000000001", revisionBasis: "image", imageMeta: "ok" }],
    evidence: [{ kind: "image", status: "found", repos: ["example-org/demo-app"], revisions: ["0000000000000000000000000000000000000001"] }], history: [],
  },
  "GET /api/github/connection": { message: "ok", data: { configured: true, connected: true, accountLogin: "example-org", avatarUrl: "", installationId: 12345678 } },
  "GET /api/github/repos": { data: MOCK_AUTHORIZED_REPOS },
  "GET /api/v2/audit/logs": {
    message: "ok", total: 4, retentionDays: 90,
    data: [
      audit(1, { operation: "restart", commandId: "cmd-501", commandStatus: "success" }), audit(2, { action: "login", resource: "user", path: "/api/v2/user/login", target: { kind: "user", namespace: "", name: "admin" } }),
      audit(3, { userId: 3, username: "sre-viewer", role: 1, resource: "pod", action: "read", path: "/api/v2/ops/pods/logs", operation: "logs", status: 403, success: false, target: { kind: "pod", namespace: "shop", name: "checkout-7d9f8b6c5-x2k4j" } }),
      audit(5, { userId: 11, username: "Robin (google)", role: 0, action: "apply", resource: "application", method: "GET", path: "/api/v2/auth/federation/google/callback", status: 302, target: { kind: "application", namespace: "", name: "Robin (google)" } }),
      audit(6, { userId: 0, username: "", role: 0, action: "refuse", resource: "guest_write", method: "", path: "", status: 401, success: false, errorMessage: "login_required", ip: "", durationMs: 600_000, target: null, foldedCount: 214 }),
      audit(4, { source: "mcp", action: "read", resource: "ai_tool", tool: "query_service", path: "/mcp", target: { kind: "service", namespace: "shop", name: "recommendation-engine-worker" } }),
    ],
  },
} satisfies Handlers;
