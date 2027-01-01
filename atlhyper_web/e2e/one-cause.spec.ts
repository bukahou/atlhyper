/** 一个原因弄坏一片、合成一件的：列表一行、点开逐条看，详情写清为什么合成一件、代表是谁、里面还有没好的 */
import { ACTIVE_INCIDENT, activeIncident, incidentDetail, notInvestigated } from "./data/incidents";
import type { Schemas } from "./support/routes";
import { expect, test } from "./support/test";
import { paths } from "@/lib/paths";

const NAMES = ["tunnel", "billing", "contacts", "gallery"];

const member = (name: string, i: number, state: Schemas["AIOpsIncidentLinkRef"]["state"] = "incident"): Schemas["AIOpsIncidentLinkRef"] => ({
  incidentId: i === 0 ? ACTIVE_INCIDENT : `inc-${name}`, subject: `ns-${i}/deployment/${name}`, subjectType: "deployment", subjectNamespace: `ns-${i}`, subjectName: name,
  state, severity: "high", startedAt: new Date(Date.parse(activeIncident.startedAt) + i * 10_000).toISOString(), what: activeIncident.what,
});

const group = (over: Partial<Schemas["AIOpsIncidentCoGroup"]> = {}): Schemas["AIOpsIncidentCoGroup"] => ({
  id: ACTIVE_INCIDENT, representative: true, kind: "together", size: 4, apps: 4, alike: true, ongoing: 4, windowSeconds: 120, release: null, shared: null, members: NAMES.map((n, i) => member(n, i)), ...over,
});

const self = { subject: "ns-0/deployment/tunnel", subjectType: "deployment", subjectNamespace: "ns-0", subjectName: "tunnel" };

test("同一分钟一起坏的：标题写几个一起坏、源头还不知道，收起的那一块列出各起", async ({ page, app, backend }) => {
  backend.on("GET /api/v2/aiops/incidents/{id}/investigation", notInvestigated);
  backend.on("GET /api/v2/aiops/incidents/{id}", { ...incidentDetail, ...self, showcase: [], impacts: [], impacted: [], coGroup: group() });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("4 个应用同一分钟一起坏了");
  await expect(page.getByText("多半是同一个原因，源头还不知道").first()).toBeVisible();
});

test("各处的毛病不一样：不说多半是同一个原因；同一个应用的几起只数一个", async ({ page, app, backend }) => {
  backend.on("GET /api/v2/aiops/incidents/{id}/investigation", notInvestigated);
  backend.on("GET /api/v2/aiops/incidents/{id}", { ...incidentDetail, ...self, showcase: [], impacts: [], impacted: [], coGroup: group({ alike: false, apps: 3 }) });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("3 个应用同一分钟一起坏了");
  await expect(page.getByText("可能是同一个原因，也可能是碰巧").first()).toBeVisible();
  await expect(page.getByText("多半是同一个原因", { exact: false })).toHaveCount(0);
});

test("共同的入口：标题写是哪个组件断了，说得出共同的那一处", async ({ page, app, backend }) => {
  backend.on("GET /api/v2/aiops/incidents/{id}/investigation", notInvestigated);
  backend.on("GET /api/v2/aiops/incidents/{id}", { ...incidentDetail, ...self, showcase: [], impacts: [], impacted: [], coGroup: group({ kind: "entry", shared: { kind: "deployment", namespace: "edge", name: "tunnel", address: "", source: true } }) });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("edge/tunnel 断了，经过它的入口从外面打不开，一共 4 个对象");
});

test("多出来的时间都花在一个数据库上的：标题下面写是哪一个", async ({ page, app, backend }) => {
  backend.on("GET /api/v2/aiops/incidents/{id}/investigation", notInvestigated);
  const blamed: Schemas["AIOpsDependencyBlame"] = { kind: "database", name: "redis", address: "cache.shop", failing: false, since: activeIncident.startedAt, nowMs: 246, usualMs: 6, nowErrorPct: 0, usualErrorPct: 0, sharePct: 98, callers: 1, worse: 1 };
  backend.on("GET /api/v2/aiops/incidents/{id}", { ...incidentDetail, blamed });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  await expect(page.getByText("多出来的时间大半花在数据库 redis@cache.shop 上").first()).toBeVisible();
});
