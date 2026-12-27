/** 主控连不上（换版重启的那一两分钟）：照实说连不上，不说成没有集群、没有权限；连上后不用刷新页面 */
import type { Page } from "@playwright/test";
import { CLUSTER } from "./data/session";
import { expect, test } from "./support/test";
import { sentence } from "./support/wording";
import { paths } from "@/ui/paths";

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

for (const [name, path] of [
  ["总览", paths.home()],
  ["日志", paths.logs()],
  ["AI 应用", paths.aiApps()],
  ["提问", paths.ask()],
  ["设置：接收人", paths.notify()],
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
