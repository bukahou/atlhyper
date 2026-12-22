/** 登录、权限、集群、顶栏与侧栏：每一页都要的 */
import type { Handlers, Schemas } from "../support/routes";
import { ago, DAY, HOUR } from "./time";

export const CLUSTER = "demo";

export const admin: Schemas["AuthMeUser"] = { id: 1, username: "admin", displayName: "Admin", email: "admin@example.com", role: 3 };

/** 每种权限最低要几级 */
export const minLevels: Record<Schemas["Permission"], Schemas["UserLevel"]> = {
  "cluster.read": 0,
  "events.read": 0,
  "metrics.read": 0,
  "slo.read": 0,
  "apm.summary.read": 0,
  "logs.stats.read": 0,
  "aiops.read": 0,
  "workload.env.read": 1,
  "logs.read": 1,
  "traces.read": 1,
  "commands.read": 1,
  "github.status.read": 1,
  "ai.chat": 1,
  "profiles.read": 1,
  "code.read": 1,
  "capacity.refresh": 2,
  "ai.conversation.delete": 1,
  "secret.read": 2,
  "pod.logs.read": 2,
  "cluster.operate": 2,
  "audit.read": 2,
  "notify.manage": 2,
  "slo.manage": 2,
  "ai.analyze": 2,
  "ai.settings.read": 2,
  "incident.manage": 2,
  "genai.content.read": 2,
  "user.manage": 3,
  "ai.settings.write": 3,
  "github.manage": 3,
  "clusters.manage": 3,
};

export const permissionsAt = (level: Schemas["UserLevel"]) => (Object.keys(minLevels) as Schemas["Permission"][]).filter((p) => minLevels[p] <= level);

export const me = (user: Schemas["AuthMeUser"] | null): Schemas["AuthMeResponse"] => ({
  message: "ok",
  data: { user, level: user?.role ?? 0, permissions: permissionsAt(user?.role ?? 0) },
});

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

export const sessionData = {
  "GET /api/v2/auth/me": me(admin),
  "POST /api/v2/auth/session/refresh": { message: "ok", data: { accessToken: "placeholder-access-token", expiresIn: 900, user: admin } },
  "GET /api/v2/auth/providers": { message: "ok", data: [{ id: "oidc", displayName: "Example ID" }] },
  "GET /api/v2/auth/permissions": {
    message: "ok",
    data: { levels: [0, 1, 2, 3], rows: (Object.keys(minLevels) as Schemas["Permission"][]).map((permission) => ({ permission, minLevel: minLevels[permission] })) },
  },
  "GET /api/v2/clusters": { clusters: [{ clusterId: CLUSTER, status: "online", lastSeen: ago(5), nodeCount: 3, podCount: 42, otelAvailable: true }], total: 1 },
  "GET /api/v2/observe/freshness": {
    message: "ok",
    data: {
      earliestAt: ago(14 * DAY),
      signals: (["metrics", "traces", "logs", "slo", "k8s"] as const).map((signal) => ({ signal, lastDataAt: ago(12), lagSeconds: 12, status: "live" as const })),
      collectorHealthy: true,
      headline: { status: "live", at: ago(12) },
    },
  },
  "GET /api/v2/ai/conversations": { conversations, retentionDays: 30 },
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
