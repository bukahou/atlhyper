/** 登录、权限、集群、顶栏与侧栏：每一页都要的 */
import type { Handlers, Schemas } from "../support/routes";
import { minLevelOf, PERMISSIONS } from "../support/spec";
import { ago, DAY, HOUR } from "./time";

export const CLUSTER = "demo";

export const admin: Schemas["AuthMeUser"] = { id: 1, name: "Admin", username: "admin", displayName: "Admin", email: "admin@example.com", role: 3, kind: "local" };

type Permission = Schemas["Permission"];
const PERMISSION_TABLE = (PERMISSIONS as Permission[]).map((permission) => ({ permission, minLevel: minLevelOf(permission) }));
export const permissionsAt = (level: Schemas["UserLevel"]) => PERMISSION_TABLE.filter((p) => p.minLevel <= level).map((p) => p.permission);

interface OwnAccountCase {
  /** 配没配发信 */
  mail?: boolean;
  /** 名单上的邮箱还没确认过；确认时预先填好 suggested */
  unconfirmed?: boolean;
  suggested?: string;
}

/** 本人能改自己账号上的哪几样（后端的规矩在 auth/localaccounts 里，这里照着它给） */
function ownAccount(user: Schemas["AuthMeUser"], { mail = true, unconfirmed = false, suggested = "" }: OwnAccountCase): Schemas["OwnAccount"] {
  if (user.kind === "social") return { canRename: false, passwordBy: "none", canAddEmail: false, emailUnconfirmed: false, suggestedEmail: "" };
  const usable = user.email !== "" && !unconfirmed;
  return { canRename: true, passwordBy: mail && usable ? "code" : "current", canAddEmail: mail && !usable, emailUnconfirmed: unconfirmed, suggestedEmail: suggested };
}

export const me = (user: Schemas["AuthMeUser"] | null, own: OwnAccountCase = {}): Schemas["AuthMeResponse"] => ({
  message: "ok",
  data: { user, account: user && ownAccount(user, own), level: user?.role ?? 0, permissions: permissionsAt(user?.role ?? 0) },
});

export const accountRules = (over: Partial<Schemas["AccountRules"]> = {}): Schemas["AccountRulesResponse"] => ({
  message: "ok",
  data: { minPasswordLength: 12, maxPasswordLength: 128, setupCodeHours: 24, lockThreshold: 10, maxLockMinutes: 55, canMailCode: true, codeDigits: 6, codeMinutes: 10, codeResendSeconds: 60, ...over },
});
/** 验证码寄出去了 */
export const codeMailed: Schemas["MailCodeResponse"] = { message: "ok", data: { resendAfterSeconds: 60, codeMinutes: 10 } };

export const conversations: Schemas["AIConversation"][] = [
  ["Why did checkout get slow in the last 24 hours, and which release or dependency change is the most likely cause of it?", 12],
  ["Which node is the tightest?", 4],
  ["Is the orders database still healthy after yesterday's maintenance window on the storage network and the follow-up restart?", 6],
].map(([title, messageCount], i) => ({
  id: 11 - i,
  userId: 1,
  clusterId: CLUSTER,
  title: title as string,
  messageCount: messageCount as number,
  totalInputTokens: 52000,
  totalOutputTokens: 3100,
  totalToolCalls: 5,
  createdAt: ago((i + 1) * 5 * HOUR),
  updatedAt: ago((i + 1) * 4 * HOUR),
}));

/** 允许页问的内容 */
export const connectPrompt: Schemas["ConnectPrompt"] = {
  ticket: "placeholder-ticket",
  program: { id: "https://claude.ai/oauth/web", host: "claude.ai", claimedName: "Claude" },
  account: { id: admin.id, name: admin.name, level: 3 },
  canSee: ["incidents", "cluster", "k8s_events", "metrics", "services", "slo", "logs", "traces", "env_values", "container_logs"],
  returnsTo: "claude.ai",
  returnsToThisComputer: false,
};

export const sessionData = {
  "GET /api/v2/auth/me": me(admin),
  "POST /api/v2/auth/session/refresh": { message: "ok", data: { accessToken: "placeholder-access-token", expiresIn: 900, user: admin } },
  "GET /api/v2/auth/account-rules": accountRules(),
  "GET /api/v2/auth/account/programs": {
    message: "ok",
    data: {
      enabled: true, endpoint: "https://atlhyper.example.com/mcp",
      programs: [
        { id: "https://claude.ai/oauth/web", host: "claude.ai", claimedName: "Claude", connectedAt: ago(9 * DAY), lastUsedAt: ago(20 * 60) },
        { id: "https://observability-assistant.example.com/oauth/client-metadata.json", host: "observability-assistant.example.com", claimedName: "Example observability assistant for the platform team", connectedAt: ago(2 * HOUR), lastUsedAt: null },
      ],
    },
  },
  "POST /api/v2/auth/connect/request": { message: "ok", data: { prompt: connectPrompt } },
  "GET /api/v2/auth/refused-account": { message: "ok", data: null },
  "GET /api/v2/auth/providers": { message: "ok", data: [{ id: "google", displayName: "Google", available: true }] },
  "GET /api/v2/auth/permissions": {
    message: "ok",
    data: { levels: [0, 1, 2, 3], rows: PERMISSION_TABLE },
  },
  "GET /api/v2/clusters": { clusters: [{ clusterId: CLUSTER, status: "online", lastSeen: ago(5), nodeCount: 3, podCount: 42, otelAvailable: true }], total: 1 },
  "GET /api/v2/observe/freshness": {
    message: "ok",
    data: {
      earliestAt: ago(14 * DAY), earliestReason: "expired", clockBehindSeconds: null, intake: null,
      signals: (["metrics", "traces", "logs", "slo", "k8s"] as const).map((signal) => ({ signal, lastDataAt: ago(12), lagSeconds: 12, status: "live" as const })),
      collectorHealthy: true,
      headline: { status: "live", at: ago(12) },
    },
  },
  "GET /api/v2/ai/conversations": { conversations, retentionDays: 30, chatReady: true },
  "GET /api/v2/aiops/incidents/stats": {
    totalIncidents: 9,
    activeIncidents: 1,
    mttr: 1240,
    recurrenceRate: 0.11,
    bySeverity: { critical: 1, high: 3, medium: 5 },
    byState: { incident: 1, stable: 8 },
    topRootCauses: [{ entityKey: "shop/service/checkout", count: 3 }],
  },
  "GET /api/v2/search": { truncated: false, unavailable: [], hits: [] },
  "GET /api/v2/about": {
    master: { version: "v1.5.0-abc1234", commit: "abc1234", startedAt: ago(3 * DAY) },
    schemaVersion: 83,
    agents: [{ clusterId: CLUSTER, version: "v1.5.0-abc1234", status: "online", lastSeen: ago(5) }],
    components: [
      { key: "master", state: "ok", detail: { code: "about.master_running", params: { uptimeSeconds: 3 * DAY } } },
      { key: `agent:${CLUSTER}`, state: "ok", detail: { code: "about.agent_online", params: { lastSeenSeconds: 5 } } },
      { key: `telemetry:${CLUSTER}`, state: "ok", detail: { code: "about.telemetry_ok", params: {} } },
      { key: "llm", state: "ok", detail: { code: "about.llm_ok", params: { provider: "Example model" } } },
    ],
  },
} satisfies Handlers;
