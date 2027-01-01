/** 维护时段：新建、改、删都走得通，发出去的内容对 */
import { maintenanceLimits, maintenanceWindows } from "./data/settings";
import { ago, DAY, NOW } from "./data/time";
import type { FakeBackend } from "./support/backend";
import type { Schemas } from "./support/routes";
import { expect, test } from "./support/test";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";

type Window = Schemas["MaintenanceWindow"];

/** 记得住改动的后端：新建、改、删之后，列表跟着变 */
function keepWindows(backend: FakeBackend) {
  let windows: Window[] = maintenanceWindows;
  const from = (id: number, r: Schemas["MaintenanceWindowRequest"]): Window => ({
    id, name: r.name ?? "", clusterId: r.clusterId ?? "", namespace: r.namespace ?? "", subject: r.subject ?? "", kind: r.kind, startsAt: r.startsAt ?? null, endsAt: r.endsAt ?? null, weekdays: r.weekdays ?? [], startTime: r.startTime ?? null, durationMinutes: r.durationMinutes ?? null, timeZone: r.timeZone ?? null,
    enabled: r.enabled ?? true, state: "upcoming", occurrence: { startsAt: ago(-DAY), endsAt: ago(-DAY - 1800) }, createdBy: "admin", createdAt: NOW, updatedAt: NOW,
  });
  backend.on("GET /api/v2/maintenance-windows", () => ({ message: "ok", data: windows, total: windows.length, limits: maintenanceLimits }));
  backend.on("POST /api/v2/maintenance-windows", ({ body }) => {
    windows = [...windows, from(9, body)];
    return { message: "ok" };
  });
  backend.on("PUT /api/v2/maintenance-windows/{id}", ({ params, body }) => {
    windows = windows.map((w) => (w.id === Number(params.id) ? from(w.id, body) : w));
    return { message: "ok" };
  });
  backend.on("DELETE /api/v2/maintenance-windows/{id}", ({ params }) => {
    windows = windows.filter((w) => w.id !== Number(params.id));
    return { message: "ok" };
  });
}

test.beforeEach(async ({ app, backend }) => {
  keepWindows(backend);
  await app.open(paths.notify("maintenance"));
});

test("新建一条每周的", async ({ page, app, backend, t }) => {
  const m = t.ui.maintenance;
  await page.getByRole("button", { name: m.add }).first().click();
  const dialog = page.getByRole("dialog", { name: m.form.createTitle });
  await dialog.locator("input").and(dialog.getByLabel(m.form.name, { exact: true })).fill("Database backup");
  for (const day of [2, 4]) await dialog.getByRole("button", { name: m.weekday.paren[day], exact: true }).click();
  await dialog.locator("input").and(dialog.getByLabel(m.form.startTime, { exact: true })).fill("02:30");
  await dialog.locator("input").and(dialog.getByLabel(m.form.duration, { exact: true })).fill("30");
  await dialog.getByRole("button", { name: m.add }).click();
  await expect(dialog).toHaveCount(0);
  await app.settled();
  await expect(page.getByText("Database backup", { exact: true }).first()).toBeVisible();
  const [{ body }] = backend.callsTo("POST /api/v2/maintenance-windows");
  expect(body).toMatchObject({ name: "Database backup", kind: "weekly", startTime: "02:30", durationMinutes: 30, timeZone: "Asia/Tokyo", enabled: true });
  expect((body as { weekdays: number[] }).weekdays).toEqual(expect.arrayContaining([2, 4]));
});

test("改名字、删掉", async ({ page, app, backend, t }) => {
  const m = t.ui.maintenance;
  const row = (name: string) => page.getByRole("listitem").filter({ hasText: name });
  await row("Weekly router reboot").getByRole("button", { name: m.row.edit }).click();
  const dialog = page.getByRole("dialog", { name: m.form.editTitle });
  await dialog.locator("input").and(dialog.getByLabel(m.form.name, { exact: true })).fill("Router reboot");
  await dialog.getByRole("button", { name: m.form.save }).click();
  await expect(dialog).toHaveCount(0);
  await app.settled();
  expect(backend.callsTo("PUT /api/v2/maintenance-windows/{id}")).toMatchObject([{ params: { id: "1" }, body: { name: "Router reboot", weekdays: [1], startTime: "07:00", durationMinutes: 20 } }]);

  await row("Router reboot").getByRole("button", { name: m.confirm.delete.confirm }).click();
  const confirm = page.getByRole("dialog", { name: fill(m.confirm.delete.title, { name: "Router reboot" }) });
  await confirm.getByRole("button", { name: m.confirm.delete.confirm }).click();
  await expect(confirm).toHaveCount(0);
  await app.settled();
  await expect(page.getByText("Router reboot")).toHaveCount(0);
  await expect(page.getByText("Storage network maintenance").first()).toBeVisible();
  expect(backend.callsTo("DELETE /api/v2/maintenance-windows/{id}")).toMatchObject([{ params: { id: "1" } }]);
});
