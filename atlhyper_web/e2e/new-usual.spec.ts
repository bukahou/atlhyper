/** 「就当新的平时」：满一天没回到原来水平的事件给按钮，点了先写明认下哪几项、会怎样；认过了的写谁认的、能撤回；没有权限的只看得到字 */
import { ACTIVE_INCIDENT, incidentDetail } from "./data/incidents";
import { ago, HOUR } from "./data/time";
import { expect, test } from "./support/test";
import { paths } from "@/lib/paths";
import type { IncidentNewUsual } from "@/types/incident-view";

const since = ago(26 * HOUR);
const offer: IncidentNewUsual = {
  status: "available", action: "accept", since, availableAt: null, blockers: [], acceptedBy: "", acceptedAt: null, until: null, undoneBy: "", endedAt: null,
  items: [{ entityKey: "shop/service/checkout", metric: "sustained_latency", endReason: "", usual: { unit: "ms", now: 480, sameTime: 240, days: 7, earlier: 231, since } }],
};
const detail = "GET /api/v2/aiops/incidents/{id}";

test("能认：弹窗写明认下的几项，点了把看到的几项带上；认过了的能撤回", async ({ page, app, backend, t }) => {
  const s = t.ui.incidentPage.newUsual;
  backend.on(detail, { ...incidentDetail, newUsual: offer });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  await page.getByRole("button", { name: s.accept }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByText(s.confirm.rules)).toBeVisible();
  await expect(dialog.getByText("480", { exact: false }).first()).toBeVisible();
  const accepted = { ...incidentDetail, state: "stable" as const, closeReason: "new_usual", newUsual: { ...offer, status: "accepted", action: "undo", acceptedBy: "alice", acceptedAt: ago(HOUR), until: ago(-6 * 24 * HOUR) } } as typeof incidentDetail;
  backend.on("POST /api/v2/aiops/incidents/{id}/new-usual", () => {
    backend.on(detail, accepted);
    return undefined;
  });
  const sent = page.waitForRequest((r) => r.method() === "POST" && r.url().endsWith("/new-usual"));
  await dialog.getByRole("button", { name: s.accept }).click();
  expect((await sent).postDataJSON()).toEqual({ items: [{ entityKey: "shop/service/checkout", metric: "sustained_latency", now: 480 }] });
  await expect(page.getByRole("button", { name: s.undo, exact: true })).toBeVisible();
  await expect(page.locator(".g-todo").getByText("alice", { exact: false }).first()).toBeVisible();
});

test("没有处理事件的权限：看得到谁认的，没有按钮", async ({ page, app, backend, t }) => {
  const s = t.ui.incidentPage.newUsual;
  backend.on(detail, { ...incidentDetail, newUsual: { ...offer, action: "" } });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  await expect(page.locator(".g-todo").getByText("480", { exact: false })).toBeVisible();
  await expect(page.getByRole("button", { name: s.accept })).toHaveCount(0);
});
