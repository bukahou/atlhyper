/**
 * 节点与机器页的「谁在用」：排行、指着图上哪一刻看那一刻、停在那里；没有权限、说不出时各写什么。
 */
import type { Page } from "@playwright/test";
import { paths } from "@/ui/paths";
import { machinePrograms } from "./data/machines";
import type { Schemas } from "./support/routes";
import { expect, test } from "./support/test";

const MACHINE = "GET /api/v2/machines/{id}/programs";
const NODE = "GET /api/v2/node-metrics/{name}/programs";
const none = (state: Schemas["MachinePrograms"]["state"]): Schemas["MachinePrograms"] => ({ ...machinePrograms.machine, state, lists: [], notCounted: [] });
const block = (page: Page) => page.locator("main .use");
const rank = (page: Page, title: string) => block(page).locator(".use-rank", { hasText: title });
const names = (page: Page, title: string) => rank(page, title).locator("li:not(.none) b");
const REPORT = "nightly-report-with-a-rather-long-name.py";

test.describe("一台机器", () => {
  test("现在是谁：三张排行，最多的在前，写着在哪个服务里", async ({ page, app, consoleErrors, t }) => {
    const s = t.ui.whoUses;
    await app.open(paths.machine("backup-01"));
    await expect(block(page).locator(".use-hd span")).toHaveText(s.now);
    await expect(names(page, s.most.cpu).first()).toHaveText(REPORT);
    await expect(rank(page, s.most.cpu).locator("li").first()).toContainText(s.inside.replace("{unit}", "cron"));
    await expect(names(page, s.most.memory).first()).toHaveText("postgresql");
    await expect(names(page, s.most.cpu).last()).toHaveText(s.named.other);
    // 前五个，其余的点开
    await expect(names(page, s.most.cpu)).toHaveCount(6);
    await rank(page, s.most.cpu).getByRole("button").click();
    await expect(names(page, s.most.cpu)).toHaveCount(9);
    expect(consoleErrors).toEqual([]);
  });

  test("指着图上哪一刻，排行就是那一刻的，格子不变高；点一下停在那里，再回到现在", async ({ page, app, t }) => {
    const s = t.ui.whoUses;
    await app.open(paths.machine("backup-01"));
    const chart = block(page).locator(".use-stack svg");
    await chart.scrollIntoViewIfNeeded();
    const height = (await rank(page, s.most.cpu).boundingBox())!.height;
    await chart.hover({ position: { x: 60, y: 60 } });
    await expect(names(page, s.most.cpu).first()).toHaveText("postgresql");
    await expect(rank(page, s.most.cpu)).not.toContainText(REPORT);
    expect((await rank(page, s.most.cpu).boundingBox())!.height).toBe(height);
    await page.mouse.move(2, 2);
    await expect(names(page, s.most.cpu).first()).toHaveText(REPORT);
    // 上面那几张图里指着的也一样
    await chart.click({ position: { x: 60, y: 60 } });
    await page.mouse.move(2, 2);
    await expect(names(page, s.most.cpu).first()).toHaveText("postgresql");
    await block(page).getByRole("button", { name: s.backNow }).click();
    await expect(names(page, s.most.cpu).first()).toHaveText(REPORT);
  });

  test("磁盘能只看写；图能换成内存、磁盘", async ({ page, app, t }) => {
    const s = t.ui.whoUses;
    await app.open(paths.machine("backup-01"));
    await rank(page, s.most.disk).getByRole("button", { name: s.parts.write, exact: true }).click();
    await expect(rank(page, s.most.disk).locator("li").first()).toContainText("MiB/s");
    await block(page).locator(".use-stack").getByRole("button", { name: s.shows.disk }).click();
    await expect(block(page).locator(".use-stack h2")).toHaveText(s.each.write);
  });

  test("老系统不记读写：那一格写明，图不给选", async ({ page, app, backend, t }) => {
    const s = t.ui.whoUses;
    backend.on(MACHINE, { ...machinePrograms.machine, lists: machinePrograms.machine.lists.slice(0, 2), notCounted: ["disk", "read", "write"] });
    await app.open(paths.machine("backup-01"));
    await expect(rank(page, s.most.disk)).toContainText(s.notCounted.disk);
    await expect(block(page).locator(".use-stack").getByRole("button", { name: s.shows.disk })).toHaveCount(0);
  });

  for (const [state, links] of [["agent_old", 1], ["station_old", 1], ["not_on_mac", 0], ["no_data", 0]] as const) {
    test(`说不出（${state}）：一行写为什么`, async ({ page, app, backend, t }) => {
      backend.on(MACHINE, none(state));
      await app.open(paths.machine("backup-01"));
      const line = page.locator("main .fold-ln", { hasText: t.ui.whoUses.title });
      await expect(line).toContainText(t.ui.whoUses.states[state]);
      await expect(line.getByRole("link", { name: t.ui.whoUses.update })).toHaveCount(links);
      await expect(block(page)).toHaveCount(0);
    });
  }
});

test("机器上关着：说关着，不说 Agent 旧；点过去就能打开", async ({ page, app, backend, t }) => {
  const s = t.ui.machines.collect;
  backend.on(MACHINE, none("off"));
  await app.open(paths.machine("backup-01"));
  const line = page.locator("main .fold-ln", { hasText: t.ui.whoUses.title });
  await expect(line).toContainText(t.ui.whoUses.states.off);
  await line.getByRole("button", { name: s.menu }).click();
  await expect(page.getByRole("dialog").getByRole("checkbox", { name: s.programs })).toBeVisible();
});

test("节点：Pod 合成一行，另有不在 Pod 里的；Agent 旧时说升级安装包", async ({ page, app, backend, t }) => {
  const s = t.ui.whoUses;
  await app.open(paths.node("node-2"));
  await expect(names(page, s.most.cpu)).toHaveText([s.named.pods, "k3s", "containerd", "systemd-journald", s.named.other]);
  backend.on(NODE, none("agent_old"));
  await page.reload();
  await expect(page.locator("main .fold-ln", { hasText: s.title })).toContainText(s.states.agent_old_node);
  backend.on(NODE, none("off"));
  await page.reload();
  await expect(page.locator("main .fold-ln", { hasText: s.title })).toContainText(s.states.off_node.replace("{setting}", "agent.programUsage.enabled"));
});

test("地址带着一段时间：图与谁在用都只问那一段，写整段的平均；顶上写着是哪一段，回得到现在", async ({ page, app, t }) => {
  const s = t.ui.whoUses;
  const asked: URLSearchParams[] = [];
  page.on("request", (r) => {
    const url = new URL(r.url());
    if (/\/api\/.*\/(history|programs)$/.test(url.pathname)) asked.push(url.searchParams);
  });
  const [from, to] = [new Date(Date.now() - 30 * 3600_000).toISOString(), new Date(Date.now() - 29 * 3600_000).toISOString()];
  for (const [href, back] of [[paths.node("node-2", { from, to }), paths.node("node-2")], [paths.machine("backup-01", { from, to }), paths.machine("backup-01")]]) {
    asked.length = 0;
    await app.open(href);
    await expect(block(page).locator(".use-hd span")).toHaveText(s.average);
    expect(asked.map((q) => [q.get("start"), q.get("end"), q.get("hours")])).toEqual([[from, to, null], [from, to, null]]);
    await expect(page.locator(".gauges .ga-sl")).toHaveCount(0); // 仪表写的是现在，里面不画过去的
    await page.getByRole("link", { name: t.ui.time.fixedRangeBack }).click();
    await expect(page).toHaveURL(new RegExp(`${back}$`));
    await expect(block(page).locator(".use-hd span")).toHaveText(s.now);
  }
});

test.describe("没有登录", () => {
  test.use({ viewer: "guest" });
  test("给锁，不去问，页面上没有程序名", async ({ page, app, t }) => {
    let asked = false;
    page.on("request", (r) => { asked ||= r.url().includes("/programs"); });
    await app.open(paths.machine("backup-01"));
    await expect(page.locator("main .card", { hasText: t.ui.whoUses.title }).locator(".lock")).toBeVisible();
    await expect(page.locator("main")).not.toContainText("postgresql");
    expect(asked).toBe(false);
  });
});
