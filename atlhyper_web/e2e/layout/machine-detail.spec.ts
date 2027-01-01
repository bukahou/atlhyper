/** 节点详情与外面机器的详情：同一套仪表与面积图；取不到的不占一格；指着哪一刻，几张图一起看那一刻 */
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { infraData, machineGauges } from "../data/infra";
import { SILENT } from "../data/machines";
import { expect, test } from "../support/test";

test("盘的健康：和空间写在同一格；读不到的写为什么；没有打开时写怎么才有", async ({ page, app, t }) => {
  const s = t.ui.infra.node.health;
  await app.open(paths.node("node-2"));
  const tiles = page.locator(".disks .disk");
  const data = tiles.filter({ hasText: "/data" });
  await expect(data).toContainText(t.ui.what.hardware.problems.sectors_growing);
  await expect(data).toContainText("16");
  await expect(data).toContainText(fill(s.span.years, { n: 4.1 }));
  await expect(tiles.filter({ hasText: "nvme0n1" })).toContainText(s.known);
  await expect(tiles.filter({ hasText: "md0" })).toContainText(fill(s.raidOf, { n: 1, all: 2 }));
  await expect(page.locator(".fold-ln").filter({ hasText: s.unread })).toContainText(`sdc${t.ui.join.colon}${s.why.usb}`);
  await app.open(paths.node("node-3"));
  await expect(page.locator(".fold-ln").filter({ hasText: s.title })).toContainText("agent.diskHealth.enabled");
});

const NODE = "GET /api/v2/observe/metrics/nodes/{name}";

/** 机器自己的那几张图；「谁在用」的那一幅本来就独占一行 */
const CHARTS = ".plot:not(.use-stack)";

test("节点：六个仪表写多少、与平时比、还剩多少；还在学的照实说；网卡断过的写在网络那一格", async ({ page, app, t }) => {
  const s = t.ui.infra.node.gauges;
  await app.open(paths.node("node-2"));
  const gauges = page.locator(".gauge");
  await expect(gauges).toHaveCount(6);
  await expect(gauges.nth(0)).toContainText("49%");
  await expect(gauges.nth(0)).toContainText(fill(s.usual.higher, { delta: 31, value: 18 }));
  await expect(gauges.nth(1)).toContainText(fill(s.free, { size: "4 GiB" }));
  await expect(gauges.filter({ hasText: s.names.network })).toContainText(fill(t.ui.infra.nic.tags.dropped, { n: 2 }));
  await app.open(paths.node("node-3"));
  await expect(gauges.nth(0)).toContainText(fill(s.usual.learning, { n: 40, of: 100 }));
  await expect(gauges.nth(2)).toContainText("54%"); // 仪表说系统盘，更满的数据盘在下面自己那一格
  await expect(gauges.nth(2)).not.toContainText("/mnt/data");
  await expect(page.locator(".disks .disk").nth(1)).toContainText("/mnt/data");
});

test("虚拟机：没有温度，仪表与图都不留空格，收成一行小字；别的与节点同一套", async ({ page, app, t }) => {
  const s = t.ui.infra.node;
  await app.open(paths.machine("backup-01"));
  await expect(page.locator(".gauge")).toHaveCount(5);
  await expect(page.locator(".gauge", { hasText: s.gauges.names.temp })).toHaveCount(0);
  await expect(page.getByText(fill(s.gauges.absent.unavailable, { what: s.gauges.names.temp }))).toBeVisible();
  await expect(page.getByText(fill(s.charts.none, { what: s.charts.titles.temp }))).toHaveCount(0); // 说过一遍了
  await expect(page.locator(CHARTS)).toHaveCount(6);
  await expect(page.locator(".plot h2", { hasText: s.charts.titles.temp })).toHaveCount(0);
  await expect(page.locator(".plot h2").first()).toHaveText(s.charts.titles.cpu);
});

test("系统盘是卷、刚接上的：各写为什么，不给一个 0", async ({ page, app, backend, t }) => {
  const s = t.ui.infra.node.gauges;
  const detail = infraData[NODE]({ params: { name: "node-1" } } as never) as { message: string; data: object };
  for (const [name, reason, what] of [["lvm", "lvm_volume", s.names.diskIO], ["fresh", "pending", `${s.names.cpu}、${s.names.diskIO}、${s.names.network}`]] as const) {
    backend.on(NODE, { ...detail, data: { ...detail.data, gauges: machineGauges(name) } } as never);
    await app.open(paths.node("node-1"));
    await expect(page.getByText(fill(s.absent[reason], { what }))).toBeVisible();
    await expect(page.locator(".gauge", { hasText: s.names.diskIO })).toHaveCount(0);
  }
});

test("指着一张图的哪一刻，几张图都画那条竖线，标题里的数换成那一刻的；移开就回到现在", async ({ page, app }) => {
  await app.open(paths.node("node-2"));
  const plots = page.locator(CHARTS);
  await expect(plots).toHaveCount(7);
  const now = await plots.locator("header strong").allTextContents();
  await page.locator(".plot.m-cpu svg").hover({ position: { x: 120, y: 60 } });
  await expect(page.locator(`${CHARTS} .ar-at`)).toHaveCount(7);
  await expect(page.locator(".use-stack .ar-at")).toHaveCount(1); // 下面「谁在用」那一幅也是同一刻
  const clocks = await page.locator(`${CHARTS} .ar-at text`).allTextContents();
  expect(new Set(clocks).size).toBe(1);
  expect(await plots.locator("header strong").allTextContents()).not.toEqual(now);
  await page.mouse.move(5, 5);
  await expect(page.locator(".plot .ar-at")).toHaveCount(0);
  expect(await plots.locator("header strong").allTextContents()).toEqual(now);
});

for (const [name, path] of [["节点与机器", paths.infra()], ["节点详情", paths.node("node-2")], ["机器详情", paths.machine("report-vm")]] as const) {
  test(`手机上不横着滚，宽屏铺满：${name}`, async ({ page, app }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await app.open(path);
    await app.settled();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
    for (const wrap of await page.locator(".fleet .tblwrap").all()) expect(await wrap.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);
    await page.setViewportSize({ width: 2560, height: 1300 });
    await app.settled();
    expect(await page.locator("main.content").evaluate((el) => el.getBoundingClientRect().width)).toBeGreaterThan(2100);
  });
}

test("没有内容的几块各一行：说为什么没有，要改的后面跟着按钮，脚本怎么写进来点开看；最上面说过看不到 Docker 的不再说", async ({ page, app, t }) => {
  const s = t.ui.machines;
  await app.open(paths.machine(SILENT));
  for (const id of ["scripts", "apps", "containers"]) expect((await page.locator(`#${id}`).boundingBox())!.height, id).toBeLessThan(60);
  await expect(page.locator("#apps").getByRole("button", { name: s.collect.menu, exact: true })).toBeVisible();
  await expect(page.locator("#scripts")).not.toContainText(s.scripts.how);
  await page.locator("#scripts").getByRole("button").click();
  await expect(page.locator("#scripts")).toContainText(s.scripts.how);

  await app.open(paths.machine("report-vm"));
  await expect(page.getByText(s.containers.line.missing)).toHaveCount(0);
  await expect(page.locator("#containers")).toHaveCount(0);
  await expect(page.locator("#scripts").getByRole("table")).toBeVisible();
});

test("几张图排成几行：1440、1920、2560 宽都不留一格独占一行", async ({ page, app }) => {
  for (const path of [paths.node("node-2"), paths.machine("backup-01"), paths.service("shop", "checkout", "runtime")]) {
    await app.open(path);
    for (const width of [1440, 1920, 2560]) {
      await page.setViewportSize({ width, height: 1000 });
      await app.settled();
      const rows = new Map<number, number>();
      for (const box of await page.locator(CHARTS).evaluateAll((els) => els.map((el) => Math.round(el.getBoundingClientRect().top)))) rows.set(box, (rows.get(box) ?? 0) + 1);
      if (rows.size > 1) expect(Math.min(...rows.values()), `${path} ${width}`).toBeGreaterThan(1);
    }
  }
});

test("手机上表里能点着排序的列留着，每个值前面只写列名", async ({ page, app, t }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await app.open(paths.node("node-2"));
  const s = t.ui.infra.node.pods;
  const table = page.getByRole("table", { name: s.title });
  await expect(table.locator(".thsort:visible")).toHaveCount(4);
  await expect(table.locator(".tr:not(.th)").first().getByRole("button")).toHaveCount(0);
  await expect(table.locator(".tr:not(.th)").first()).toContainText(s.cols.memory);
});
