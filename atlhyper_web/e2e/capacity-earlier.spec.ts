/** 容量预测：主控存着更早的接在左边画，预测照旧只用最近那一段；太长时先画一半，点开看全部 */
import type { Page } from "@playwright/test";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { infraData } from "./data/infra";
import { ago, DAY } from "./data/time";
import { expectFits } from "./support/fits";
import { addProbe } from "./support/page-checks";
import { expect, test } from "./support/test";

/** 在「多久会用完」里点中一项 */
async function openItem(app: { open: (path: string) => Promise<unknown>; settled: () => Promise<void> }, p: Page, name: string) {
  await app.open(paths.capacity());
  await p.locator(".cap-eta .tr-btn", { hasText: name }).first().click();
  await app.settled();
}

const DETAIL = "GET /api/v2/capacity/forecasts/{key}";

test("节点内存：左边淡的一段是更早的，写明预测没有用它；点一下从最早的那天画起", async ({ page: p, app, t }) => {
  const c = t.ui.capacity.chart.earlier;
  await openItem(app, p, "node-2");
  const card = p.locator(".cc").first();
  await expect(card).toContainText(fill(c.note, { days: 30 }));
  await expect(card.locator("svg")).toContainText(c.usedFrom);
  const old = card.locator(".fc-old");
  const length = async () => (await old.getAttribute("d"))!.match(/[ML]/g)!.length;
  expect(await length()).toBe(45); // 预测用的 30 天 + 往后推的 14 天，再接上预测用的第一天
  await card.getByRole("button", { name: fill(c.all, { day: ago(229 * DAY).slice(0, 10) }) }).click();
  expect(await length()).toBe(193);
  expect((await old.getAttribute("d"))!.match(/M/g)).toHaveLength(2); // 关机的几天断开
  await expect(card.locator("svg")).toContainText(ago(229 * DAY).slice(0, 10));
  await expect(card.getByRole("button", { name: /全画出来/ })).toHaveCount(0);
});

test("存储卷没有更早的、刚装上还没有：图与原来一样，一个字都不提；没读出来的写明", async ({ page: p, app, backend, t }) => {
  const c = t.ui.capacity.chart.earlier;
  await openItem(app, p, "orders-db-data");
  await expect(p.locator(".fc-area")).toBeVisible();
  await expect(p.locator(".fc-old")).toHaveCount(0);
  await expect(p.getByText(c.name, { exact: true })).toHaveCount(0);

  const answer = infraData[DETAIL];
  const withEarlier = (unread: boolean) => backend.on(DETAIL, (r) => ({ ...answer(r), earlier: { points: [], dataFrom: null, unread } }));
  withEarlier(false);
  await openItem(app, p, "node-2");
  await expect(p.locator(".fc-area")).toBeVisible();
  await expect(p.locator(".fc-old")).toHaveCount(0);
  await expect(p.getByText(c.unread)).toHaveCount(0);
  withEarlier(true);
  await openItem(app, p, "node-2");
  await expect(p.getByText(c.unread)).toBeVisible();
});

for (const [name, size] of Object.entries({ 宽屏: { width: 1440, height: 900 }, 手机: { width: 390, height: 844 } }))
  test(`更早的一段在${name}上放得下，画一半与全画都是`, async ({ page: p, app, t }) => {
    await p.setViewportSize(size);
    await addProbe(p);
    await openItem(app, p, "node-2");
    await expectFits(p);
    await p.getByRole("button", { name: fill(t.ui.capacity.chart.earlier.all, { day: ago(229 * DAY).slice(0, 10) }) }).click();
    await expectFits(p);
  });
