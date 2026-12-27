/** 没有深入查过、只有自动写的初步看法：事件页、列表、总览都看得到，写明没有查证过，不说「还没查过」「没有查」 */
import { fill } from "@/ui/format/template";
import { paths } from "@/ui/paths";
import { ACTIVE_INCIDENT, activeIncident, incidentsData, notInvestigated } from "./data/incidents";
import { insightsData } from "./data/insights";
import { ago, MINUTE } from "./data/time";
import { expect, test } from "./support/test";

const CAUSE = "checkout probably leaks memory";
const quickLook = { at: ago(30 * MINUTE), cause: CAUSE, summary: "checkout hit its memory limit and restarted twice" };

test("事件页：写初步看法与它没有查证过，还能开始深入查", async ({ page, app, backend, t }) => {
  backend.on("GET /api/v2/aiops/incidents/{id}/investigation", { ...notInvestigated, quickLook });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const m = t.ui.incidentPage.main;
  const card = page.locator(".g-why");
  await expect(card.getByRole("heading", { name: m.noneQuick })).toBeVisible();
  for (const text of [quickLook.cause, quickLook.summary, m.quickNote.split("{time}")[1]]) await expect(card.getByText(text)).toBeVisible();
  await expect(card.getByText(m.none, { exact: true })).toHaveCount(0);
  await expect(card.getByRole("button", { name: t.ui.incidents.investigation.start })).toBeVisible();
});

test("列表与总览：为什么写初步看法", async ({ page, app, backend, t }) => {
  const cause = { state: "quick" as const, statement: CAUSE, gap: "" };
  const list = incidentsData["GET /api/v2/aiops/incidents"]({ query: new URLSearchParams(), params: {}, body: undefined });
  backend.on("GET /api/v2/aiops/incidents", { ...list, data: [{ ...list.data[0], cause }, ...list.data.slice(1)] });
  await app.open(paths.incidents());
  const text = fill(t.ui.incidentList.cause.quick, { s: CAUSE });
  await expect(page.getByText(text)).toBeVisible();

  backend.on("GET /api/v2/overview/brief", { ...insightsData["GET /api/v2/overview/brief"], lead: { incident: { ...activeIncident, cause }, advice: "", earlierAt: null } });
  await app.open(paths.home());
  await expect(page.locator(".g-qa").getByText(text)).toBeVisible();
  await expect(page.locator(".g-qa")).toContainText(t.ui.glance.why.clear.quick);
});
