/** 节点详情与外面机器的详情：同一套仪表与面积图；取不到的不占一格；指着哪一刻，几张图一起看那一刻 */
import { fill } from "@/ui/format/template";
import { paths } from "@/ui/paths";
import { infraData, machineGauges } from "../data/infra";
import { expect, test } from "../support/test";

const NODE = "GET /api/v2/observe/metrics/nodes/{name}";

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
  await expect(gauges.nth(2)).toContainText("/mnt/data"); // 最满的不是系统盘
});

test("虚拟机：没有温度，仪表与图都不留空格，收成一行小字；别的与节点同一套", async ({ page, app, t }) => {
  const s = t.ui.infra.node;
  await app.open(paths.machine("backup-01"));
  await expect(page.locator(".gauge")).toHaveCount(5);
  await expect(page.locator(".gauge", { hasText: s.gauges.names.temp })).toHaveCount(0);
  await expect(page.getByText(fill(s.gauges.absent.unavailable, { what: s.gauges.names.temp }))).toBeVisible();
  await expect(page.getByText(fill(s.charts.none, { what: s.charts.titles.temp }))).toHaveCount(0); // 说过一遍了
  await expect(page.locator(".plot")).toHaveCount(6);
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
  const plots = page.locator(".plot");
  await expect(plots).toHaveCount(7);
  const now = await plots.locator("header strong").allTextContents();
  await page.locator(".plot.m-cpu svg").hover({ position: { x: 120, y: 60 } });
  await expect(page.locator(".plot .ar-at")).toHaveCount(7);
  const clocks = await page.locator(".plot .ar-at text").allTextContents();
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
