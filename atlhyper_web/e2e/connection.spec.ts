/** 主控连不上（换版重启的那一两分钟）：照实说连不上，不说成没有集群、没有权限；连上后不用刷新页面 */
import type { Page } from "@playwright/test";
import { CLUSTER } from "./data/session";
import { NOW } from "./data/time";
import { expect, test } from "./support/test";
import { sentence } from "./support/wording";
import { paths } from "@/lib/paths";

type Texts = ReturnType<typeof import("@/i18n").getTranslations>;

async function expectNoWrongReason(page: Page, t: Texts) {
  const { states, shell } = t.ui;
  for (const wrong of [shell.noCluster, states.noClusterTitle, states.lockedSee, states.lockedAskAdmin]) {
    await expect(page.getByText(wrong), `不该写「${wrong}」`).toHaveCount(0);
  }
  await expect(page.getByText(sentence(states.lockedNeedSee))).toHaveCount(0);
  await expect(page.getByText(sentence(shell.askNeedsLevel))).toHaveCount(0);
  await expect(page.getByText(sentence(states.demoBanner))).toHaveCount(0);
}

test.afterEach(({ consoleErrors }) => {
  // 断开时浏览器会把每个失败的请求写进控制台，这里只留别的报错
  consoleErrors.splice(0, consoleErrors.length, ...consoleErrors.filter((e) => !/Failed to load resource|\[Request\] Error/.test(e)));
});

test("开着页面时断开：上面写正在重连，侧栏还是原来的集群；连上后自己恢复", async ({ page, app, backend, t }) => {
  await app.open(paths.services());
  const lost = page.getByText(t.ui.states.connection.lost);
  await expect(lost).toHaveCount(0);

  backend.stopAll();
  await page.getByRole("link", { name: t.ui.shell.nav.errors, exact: true }).click();
  await expect(lost).toBeVisible();
  await expect(page.getByRole("button", { name: CLUSTER })).toBeVisible();
  await expectNoWrongReason(page, t);

  backend.start();
  await expect(lost).toHaveCount(0);
  await expect(page.getByText("context.DeadlineExceeded").first()).toBeVisible();
});

test("开着页面过了一阵主控才停，点到别的页：留在原处、写正在重连，不变成浏览器的错误页；连上后那一页自己打开", async ({ page, app, backend, t }) => {
  await page.clock.install({ time: NOW });
  await app.open(paths.services());
  let loads = 0;
  page.on("load", () => loads++);
  backend.stopAll();
  await page.clock.fastForward(6 * 60_000); // 提前取好的页放了 5 分钟就不算数了
  await page.getByRole("link", { name: t.ui.shell.nav.errors, exact: true }).click();
  await expect(page.getByText(t.ui.states.connection.lost)).toBeVisible();
  await page.clock.runFor(10_000);
  expect(new URL(page.url()).pathname).toBe(paths.services());
  await expectNoWrongReason(page, t);

  backend.start();
  await page.clock.runFor(4_000);
  await expect(page.getByText("context.DeadlineExceeded").first()).toBeVisible();
  await expect(page.getByText(t.ui.states.connection.lost)).toHaveCount(0);
  expect([new URL(page.url()).pathname, loads]).toEqual([paths.errors(), 0]);
});

for (const [name, path] of [
  ["总览", paths.home()],
  ["日志", paths.logs()],
  ["AI 应用", paths.aiApps()],
  ["提问", paths.ask()],
  ["设置：接收人", paths.notify("recv")],
]) {
  test(`打开时就断着：${name}`, async ({ page, backend, t }) => {
    backend.stop();
    await page.goto(path);
    await expect(page.getByText(t.ui.states.connection.lost)).toBeVisible();
    await expectNoWrongReason(page, t);

    backend.start();
    await expect(page.getByText(t.ui.states.connection.lost)).toHaveCount(0);
    await expect(page.getByRole("button", { name: CLUSTER })).toBeVisible();
    await expectNoWrongReason(page, t);
  });
}
