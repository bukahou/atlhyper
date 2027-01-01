/** 事件开始前后几分钟里有节点的网口断过：没查过、查清了、没有权限看结论的，页头都写得出，只说同一时刻 */
import { paths } from "@/lib/paths";
import { ACTIVE_INCIDENT, activeIncident, incidentsData, notInvestigated } from "./data/incidents";
import { ago, MINUTE } from "./data/time";
import { expect, test } from "./support/test";

test("页头写同一时刻断过网的节点，没有时不写", async ({ page, app, backend }) => {
  const chain = incidentsData["GET /api/v2/aiops/incidents/{id}/chain"]({ params: { id: ACTIVE_INCIDENT }, query: new URLSearchParams(), body: undefined });
  const head = page.locator(".g-head");
  await app.open(paths.incident(ACTIVE_INCIDENT));
  await expect(head.getByRole("heading", { level: 1 })).toBeVisible();
  await expect(head).not.toContainText("网口");

  const nearby = [{ code: "incident.nic_dropped" as const, params: { node: "node-2", count: 3, at: ago(38 * MINUTE) } }];
  backend.on("GET /api/v2/aiops/incidents/{id}/chain", { ...chain, brief: { ...chain.brief, nearby } });
  for (const investigated of [true, false]) {
    if (!investigated) backend.on("GET /api/v2/aiops/incidents/{id}/investigation", notInvestigated);
    await app.open(paths.incident(activeIncident.id));
    await expect(head).toContainText("同一时刻 node-2 的网口断过 3 次（");
  }
});
