/**
 * 看的人是谁：没登录、1 级、2 级、3 级。假后端按规格里写的权限决定给不给、裁掉哪几处，⛔ 不在这里另写一份权限：
 * 每个接口要的权限取自规格的 x-permission，每个权限最低要几级取自规格的 x-min-levels（与后端的权限表由 Go 测试核对一致）。
 * 同一个接口里按权限裁掉的内容（环境变量的值、错误的原文、谁做的……）照后端各处的规则做，规则在哪写在每一条旁边。
 */
import { me } from "../data/session";
import { containerLogs } from "../data/telemetry";
import type { FakeBackend } from "./backend";
import { Failure, type RouteKey, type Schemas } from "./routes";
import { minLevelOf, permissionOf } from "./spec";

export type Viewer = "guest" | "viewer" | "operator" | "admin";
type Permission = Schemas["Permission"];
type Can = (permission: Permission) => boolean;

const account = (id: number, name: string, role: Schemas["UserLevel"]): Schemas["AuthMeUser"] => ({ id, name, username: name.toLowerCase(), displayName: name, email: `${name.toLowerCase()}@example.com`, role, kind: "local" });

export const ACCOUNTS: Record<Viewer, Schemas["AuthMeUser"] | null> = {
  guest: null,
  viewer: account(3, "Carol", 1),
  operator: account(2, "Bob", 2),
  admin: account(1, "Admin", 3),
};

/** 以某一种人的身份打开：登录信息、每个接口给不给、内容裁掉哪几处 */
export function signInAs(backend: FakeBackend, viewer: Viewer): void {
  const user = ACCOUNTS[viewer];
  const level = user?.role ?? 0;
  const can: Can = (permission) => minLevelOf(permission) <= level;
  backend.on("GET /api/v2/auth/me", me(user));
  backend.on("POST /api/v2/auth/session/refresh", user ? { message: "ok", data: { accessToken: "placeholder-access-token", expiresIn: 900, user } } : () => new Failure(401, { error: "session expired", code: "session_expired" }));
  backend.admit = (route) => {
    const need = permissionOf(route);
    if (need === "public" || (need === "signed-in" ? user !== null : can(need as Permission))) return null;
    return user ? new Failure(403, { error: "permission denied" }) : new Failure(401, { error: "login required", code: "login_required" });
  };
  backend.trim = (key, body) => trimFor(key, body, can);
}

type Json = Record<string, unknown>;
type Trim = (body: Json, can: Can) => unknown;

/** 任意一层里的 envs[]：没有 workload.env.read 时去掉值、写明隐去了（api/gateway/middleware/redact_env.go） */
function withoutEnvValues(node: unknown): unknown {
  if (Array.isArray(node)) return node.map(withoutEnvValues);
  if (typeof node !== "object" || node === null) return node;
  return Object.fromEntries(
    Object.entries(node).map(([k, v]) => {
      if (k !== "envs" || !Array.isArray(v)) return [k, withoutEnvValues(v)];
      return [k, v.map(({ value, ...env }: Json) => (value ? { ...env, valueHidden: true } : { ...env, ...(value !== undefined && { value }) }))];
    }),
  );
}

/** 一种错误：原文与调用别人的路径是内容级（errorgroups 与 model.ErrorCallView） */
function errorGroup(g: Json, can: Can): Json {
  if (can("traces.read")) return g;
  const out: Json = { ...g, sampleMessage: "", related: [] };
  return g.call ? { ...out, operation: "", operationHidden: true, peer: "", peerHidden: g.peer !== "" } : out;
}

/** 事件里「谁做的」与通知设置里人写的名字（shared/aiops/redact.go） */
function incident(x: Json, can: Can): Json {
  const out = { ...x };
  const owner = x.owner as Json | null;
  if (!can("commands.read") && owner) out.owner = { claimedAt: owner.claimedAt, awaiting: owner.awaiting, mine: false, name: "", userId: 0 };
  if (!can("commands.read") && x.planRecovery) out.planRecovery = { ...(x.planRecovery as Json), approvedBy: [] };
  if (!can("notify.manage")) {
    if ((x.what as Json | null)?.condition) out.what = { ...(x.what as Json), condition: null };
    if (x.conditionName) Object.assign(out, { conditionName: "", conditionHidden: true });
    if (x.expected && (x.expected as Json).kind === "window") out.expected = { ...(x.expected as Json), label: "", labelHidden: true, windowId: null };
  }
  return out;
}

const withoutPeople = (items: Json[]) => items.map(({ actor: _actor, target: _target, note: _note, ...rest }) => rest);

const TRIMS: Partial<Record<RouteKey, Trim>> = {
  "GET /api/v2/errors": (body, can) => ({ ...body, items: (body.items as Json[]).map((g) => errorGroup(g, can)), contentHidden: !can("traces.read") }),
  "GET /api/v2/errors/{fingerprint}": (body, can) => ({
    ...body,
    group: errorGroup(body.group as Json, can),
    ...(!can("traces.read") && { stack: null, codeLocation: null, samples: [], sampleCommon: { sameMessage: false, message: "", sameRequest: false, rootService: "", rootOperation: "" } }),
    ...(!can("logs.read") && { logs: [] }),
    locks: { content: !can("traces.read"), logs: !can("logs.read") },
    incident: body.incident && !can("ai.analyze") ? { ...(body.incident as Json), investigation: "hidden", confidencePct: 0, hasFix: false, causeKind: "", causePct: 0 } : body.incident,
  }),
  "GET /api/v2/aiops/incidents": (body, can) => ({
    ...body,
    data: (body.data as Json[]).map((x) => ({ ...incident(x, can), ...(x.cause && !can("ai.analyze") ? { cause: { state: (x.cause as Json).state, statement: "", gap: "" } } : {}) })),
    plannedRepeats: (body.plannedRepeats as Json[]).map((p) => ({ ...p, expected: incident({ expected: p.expected }, can).expected })),
    causesHidden: !can("ai.analyze"),
  }),
  "GET /api/v2/aiops/incidents/{id}": (body, can) => ({
    ...incident(body, can),
    ...(!can("commands.read") && { timelineView: withoutPeople(body.timelineView as Json[]) }),
    // aiops.OwnerActionsFor：管不了事件的人，进行中的事件上给锁住的认领与转交
    ...(!can("incident.manage") && {
      ownerActions: (body.ownerActions as Json[]).length === 0 ? [] : ["claim", "handoff"].map((kind) => ({ kind, primary: false, locked: true, permission: "incident.manage" })),
    }),
  }),
  "GET /api/v2/aiops/incidents/{id}/evidence": (body, can) => ({
    ...body,
    // 事发时的日志是内容级（api/query/incidents/aiops_evidence.go）
    sections: (body.sections as Json[]).map((s) => ((s.title as Json).code === "evidence.logs_at_onset" && !can("logs.read") ? { ...s, items: [], locked: true, permission: "logs.read" } : s)),
  }),
  // 容器日志（没有服务名的）的正文与看 Pod 日志同一项权限（model.LogKindFor）
  "POST /api/v2/observe/logs/query": (body, can) => {
    const data = body.data as Json;
    if (can("pod.logs.read")) return body;
    return { ...body, data: { ...data, logs: (data.logs as Json[]).filter((l) => l.serviceName !== ""), containerLogs } };
  },
  "GET /api/v2/observe/services/{namespace}/{name}/conformance": (body, can) => (can("traces.read") ? body : { ...body, unrecognized: { ...(body.unrecognized as Json), hidden: true, names: [] } }),
  // model.ActionPlan.Redacted
  "GET /api/v2/plans": (body, can) => ({
    ...body,
    plans: (body.plans as Json[]).map((p) => ({
      ...p,
      ...(!can("commands.read") && { approvedBy: "", steps: (p.steps as Json[]).map((s) => ({ ...s, actor: "", note: "" })) }),
      ...(!can("ai.analyze") && p.source === "investigation" && { title: "", rationale: "", evidence: null, reasonHidden: true }),
    })),
  }),
};

function trimFor(key: RouteKey, body: unknown, can: Can): unknown {
  const trimmed = TRIMS[key]?.(body as Json, can) ?? body;
  return can("workload.env.read") ? trimmed : withoutEnvValues(trimmed);
}
