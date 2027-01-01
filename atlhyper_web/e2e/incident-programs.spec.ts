/**
 * 事件页上的「主要是谁」：一句话写开始那会儿哪几个程序用得最多，点过去是那台机器的那一段；说不出时写为什么。
 * 没有权限的不发请求、不留空；与用量无关的事件没有这一句
 */
import type { Page } from "@playwright/test";
import { paths } from "@/lib/paths";
import { ACTIVE_INCIDENT } from "./data/incidents";
import { incidentKinds } from "./data/incident-kinds";
import type { FakeBackend } from "./support/backend";
import type { Handler, RouteKey } from "./support/routes";
import { expect, test } from "./support/test";

const PROGRAMS = "GET /api/v2/aiops/incidents/{id}/programs";
const page_ = paths.incident(ACTIVE_INCIDENT);
const said = (page: Page) => page.locator("main .g-using li");
const use = (backend: FakeBackend, kind: keyof typeof incidentKinds) => {
  for (const [key, handler] of Object.entries(incidentKinds[kind])) backend.on(key as RouteKey, handler as Handler<RouteKey>);
};

test("节点的 CPU 与内存：各一句，点过去是那台节点的那一段", async ({ page, app, backend, t }) => {
  const s = t.ui.whoUses;
  use(backend, "usage");
  await app.open(page_);
  await expect(said(page)).toHaveCount(2);
  const cpu = said(page).first();
  await expect(cpu).toContainText(s.named.pods);
  await expect(cpu).toContainText("k3s");
  await expect(cpu).toContainText(/\d+%/);
  await expect(said(page).last()).toContainText("GiB");
  await cpu.getByRole("link").click();
  await expect(page).toHaveURL(/\/infra\/nodes\/node-2\?from=2027-02-01T02%3A20%3A00Z&to=2027-02-01T02%3A50%3A00Z/);
});

test("外面的机器的盘快满了：写开始前一小时谁在写，点过去是那台机器", async ({ page, app, backend, t }) => {
  use(backend, "usageDisk");
  await app.open(page_);
  await expect(said(page)).toHaveCount(1);
  await expect(said(page)).toContainText(t.ui.whoUses.incident.before.split("{total}")[0].replace("{host}", "backup-01"));
  await expect(said(page)).toContainText("nightly-report-with-a-rather-long-name.py");
  await expect(said(page).getByRole("link")).toHaveAttribute("href", /\/infra\/machines\/backup-01\?from=/);
});

test("说不出是谁：写为什么，不给点过去的", async ({ page, app, backend, t }) => {
  use(backend, "usageUnknown");
  await app.open(page_);
  await expect(said(page).first()).toContainText(t.ui.whoUses.states.agent_old_node);
  await expect(said(page).last()).toContainText(t.ui.whoUses.incident.failed);
  await expect(said(page).getByRole("link")).toHaveCount(0);
});

test("与用量无关的事件：没有这一句", async ({ page, app }) => {
  await app.open(page_);
  await expect(page.locator("main .g-why")).toBeVisible();
  await expect(page.locator("main .g-using")).toHaveCount(0);
});

test.describe("没有权限", () => {
  test.use({ viewer: "guest" });
  test("不发请求，不留空", async ({ page, app, backend }) => {
    use(backend, "usage");
    await app.open(page_);
    await expect(page.locator("main .g-why")).toBeVisible();
    await expect(page.locator("main .g-using")).toHaveCount(0);
    expect(backend.callsTo(PROGRAMS)).toEqual([]);
  });
});
