/**
 * 界面语言：没选过时按浏览器（中文 → 中文，日文 → 日文，其余 → 英文），选过的一直用选的；
 * 英文下，登录、断线、没取到与各种弹窗里也没有漏翻的中文、都放得下。
 */
import type { Page } from "@playwright/test";
import { getTranslations } from "@/i18n";
import { HTML_LANG, LANGUAGE_NAMES } from "@/i18n/language-preference";
import { ROOT_TEXTS } from "@/i18n/locales/root-texts";
import { paths } from "@/lib/paths";
import { defaultData } from "./data";
import { HOST } from "./data/slo";
import { ago, HOUR } from "./data/time";
import type { FakeBackend } from "./support/backend";
import { addProbe } from "./support/page-checks";
import { skipRetryWait } from "./support/retry";
import { Broken, type RouteKey } from "./support/routes";
import { expect, test } from "./support/test";
import { gluedSentences, leakedCodes, leftoverCjk } from "./support/wording";

const heading = (page: Page) => page.getByRole("heading", { level: 1 });

for (const [browser, language] of [["zh-TW", "zh"], ["ja-JP", "ja"], ["en-GB", "en"], ["fr-FR", "en"]] as const) {
  test.describe(`浏览器是 ${browser}`, () => {
    test.use({ locale: browser });

    test(`没选过语言：用${LANGUAGE_NAMES[language]}，<html lang> 与网页描述跟着变`, async ({ page, app }) => {
      await page.addInitScript(() => localStorage.removeItem("atlhyper-language"));
      await app.open(paths.incidents());
      await expect(heading(page)).toHaveText(getTranslations(language).ui.incidents.title);
      await expect(page.locator("html")).toHaveAttribute("lang", HTML_LANG[language]);
      await expect(page.locator('meta[name="description"]')).toHaveAttribute("content", ROOT_TEXTS[language].description);
    });
  });
}

test.describe("浏览器是英文、早就选过中文", () => {
  test.use({ locale: "en-US", language: "zh" });

  test("照旧是中文；改选 English 后刷新仍是英文", async ({ page, app }) => {
    await app.open(paths.incidents());
    await expect(heading(page)).toHaveText(getTranslations("zh").ui.incidents.title);
    await page.locator("button.user").first().click();
    await page.getByRole("button", { name: LANGUAGE_NAMES.en }).click();
    await expect(heading(page)).toHaveText(getTranslations("en").ui.incidents.title);
    await page.reload();
    await expect(heading(page)).toHaveText(getTranslations("en").ui.incidents.title);
  });
});

test.describe("英文", () => {
  test.use({ language: "en" });

  test.beforeEach(({ page }) => addProbe(page));

  test.afterEach(({ consoleErrors }) => {
    // 断开、弄坏接口时浏览器会把每个失败的请求写进控制台，这里只留别的报错
    consoleErrors.splice(0, consoleErrors.length, ...consoleErrors.filter((e) => !/Failed to load resource|\[Request\] Error/.test(e)));
  });

  /** 移到屏幕外、获得焦点才出现的那个链接：量重叠时不算 */
  const skipLink = getTranslations("en").ui.shell.skipToContent;

  async function expectEnglish(page: Page, backend: FakeBackend) {
    const found = await page.evaluate(() => {
      const p = window.pageProbe;
      return { words: p.words(), layout: { sideways: p.sideways(), cut: p.cut(), spilling: p.spilling(), overlapping: p.overlapping() } };
    });
    expect.soft(leakedCodes(found.words, { inEnglish: true }), "没有露出代码或没填的占位").toEqual([]);
    expect.soft(leftoverCjk(found.words, backend.sent), "没有漏翻的中文").toEqual([]);
    expect.soft(gluedSentences(await page.locator("body").innerText(), backend.sent), "两句之间空一格").toEqual([]);
    expect.soft({ ...found.layout, overlapping: found.layout.overlapping.filter((x) => !x.includes(skipLink)) }, "放得下").toEqual({ sideways: [], cut: [], spilling: [], overlapping: [] });
  }

  for (const width of [1440, 400]) {
    test.describe(`${width} 宽`, () => {
      test.use({ viewport: { width, height: 900 } });

      test("打开时就断着", async ({ page, backend, t }) => {
        backend.stop();
        await page.goto(paths.home());
        await expect(page.getByText(t.ui.states.connection.lost, { exact: true })).toBeVisible();
        await expectEnglish(page, backend);
      });

      test("接口都坏了", async ({ page, app, backend }) => {
        await skipRetryWait(page);
        for (const key of Object.keys(defaultData) as RouteKey[]) if (!/auth\/|\/clusters$|freshness/.test(key)) backend.on(key, (() => new Broken()) as never);
        for (const path of [paths.home(), paths.incidents(), paths.services(), paths.slo(), paths.infra(), paths.capacity(), paths.logs(), paths.aiApps(), paths.settings("ai")]) {
          await app.open(path);
          await test.step(path, () => expectEnglish(page, backend));
        }
      });

      for (const [name, path, open] of [
        ["新建接收人", paths.notify("recv"), (t) => t.notifications.receivers.add],
        ["新建规则", paths.notify("rule"), (t) => t.notifications.rules.add],
        ["新建告警条件", paths.notify("cond"), (t) => t.ui.notify.cond.add],
        ["新建静默", paths.notify("silence"), (t) => t.notifications.silences.add],
        ["新建维护时段", paths.notify("maintenance"), (t) => t.ui.maintenance.add],
        ["接入模型", paths.settings("ai"), (t) => t.ui.ai.connect],
        ["加密钥", paths.settings("ai"), (t) => t.ui.credentials.keys.add],
        ["改用途的设置", paths.settings("ai"), (t) => t.ui.ai.editBudget],
        ["改白名单", paths.settings("ai"), (t) => t.ui.ai.limits.edit],
        ["加成员", paths.settings("members"), (t) => t.ui.members.addMembers],
        ["新建服务账号", paths.settings("members"), (t) => t.ui.members.newServiceAccount],
        ["登记集群", paths.settings("clusters"), (t) => t.ui.clusters.register],
        ["改 SLO 目标", paths.slo(HOST), (t) => t.ui.slo.target.edit],
        ["改探测", paths.slo(HOST), (t) => t.ui.slo.probes.edit],
      ] as [string, string, (t: ReturnType<typeof getTranslations>) => string][]) {
        test(`弹窗：${name}`, async ({ page, app, backend, t }) => {
          backend.on("GET /api/v2/probes/config", { items: [{ host: HOST, path: "/", expect: "2xx", intervalSeconds: 60, failAfter: 3, configured: true, updatedBy: "alice", updatedAt: ago(HOUR) }], options: { expects: ["2xx", "2xx_3xx"], intervalMin: 30, intervalMax: 3600, failAfterMin: 1, failAfterMax: 10 } });
          await app.open(path);
          await page.locator("main").getByRole("button", { name: open(t), exact: true }).first().click();
          await expect(page.getByRole("dialog")).toBeVisible();
          await app.settled();
          await expectEnglish(page, backend);
        });
      }
    });
  }
});
