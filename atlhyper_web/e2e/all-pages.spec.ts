/** 每一页都打得开、显示正常：深浅两种主题 × 桌面与 400 宽，另用日文、英文走一遍 */
import type { Page } from "@playwright/test";
import { getTranslations } from "@/i18n";
import { LANGUAGES } from "@/i18n/language-preference";
import { PAGES } from "./pages";
import { addProbe, unnamedControls } from "./support/page-checks";
import { gluedSentences, leakedCodes, leftoverChinese, leftoverCjk } from "./support/wording";
import { expect, test } from "./support/test";

const WIDTHS = [
  { label: "桌面", viewport: { width: 1440, height: 900 } },
  { label: "400 宽", viewport: { width: 400, height: 860 } },
];

/** 低于这个对比度算看不清（WCAG 对大字的下限） */
const LEAST_CONTRAST = 3;

/** 没取到数据时那一块写的话：假后端都答了，哪一页都不该出现 */
const failures = LANGUAGES.map((language) => getTranslations(language).ui.states).flatMap((s) => [s.loadFailed, s.noSnapshot, s.connection.title]);

async function expectReadable(page: Page, specimen: boolean) {
  const found = await page.evaluate((least) => {
    const p = window.pageProbe;
    return { sideways: p.sideways(), cut: p.cut(), spilling: p.spilling(), overlapping: p.overlapping(), stretched: p.stretched(), switches: p.switchesWithoutText(), mouseOnly: p.mouseOnly(), faint: p.faint(least), words: p.words() };
  }, LEAST_CONTRAST);
  if (!specimen) expect.soft(found.words.filter((w) => failures.includes(w)), "内容都取到了").toEqual([]);
  expect.soft(found.sideways, "不用左右滚").toEqual([]);
  expect.soft(found.cut, "文字没有被截断到看不懂").toEqual([]);
  expect.soft(found.spilling, "字没有伸到卡片外面").toEqual([]);
  expect.soft(found.overlapping, "两段字没有压在一起").toEqual([]);
  expect.soft(found.stretched, "图里的字没有变形").toEqual([]);
  expect.soft(found.switches, "开关旁边写着它管什么").toEqual([]);
  if (!specimen) expect.soft(found.mouseOnly, "能点的键盘都走得到").toEqual([]);
  if (!specimen) expect.soft(found.faint, "字看得清").toEqual([]);
}

for (const { name, path, viewer = "admin", specimen = false } of PAGES) {
  test.describe(name, () => {
    test.use({ viewer });

    for (const { label, viewport } of WIDTHS) {
      test.describe(label, () => {
        test.use({ viewport });
        test("深浅两种主题下都显示正常", async ({ page, app }) => {
          await addProbe(page);
          await app.open(path, { showsLoading: specimen });
          await expectReadable(page, specimen);
          expect.soft(await unnamedControls(page), "按钮、链接、输入框都有名字").toEqual([]);
          expect.soft(leakedCodes(await page.evaluate(() => window.pageProbe.words())), "没有露出代码或没填的占位").toEqual([]);

          if (specimen) return;
          await page.evaluate(() => (document.documentElement.dataset.theme = "light"));
          expect.soft(await page.evaluate((least) => window.pageProbe.faint(least), LEAST_CONTRAST), "浅色下字看得清").toEqual([]);
        });
      });
    }

    test.describe("日文", () => {
      test.use({ language: "ja" });
      test("文案齐全、放得下", async ({ page, app }) => {
        await addProbe(page);
        await app.open(path, { showsLoading: specimen });
        const words = await page.evaluate(() => window.pageProbe.words());
        expect.soft(leakedCodes(words), "没有露出代码或没填的占位").toEqual([]);
        expect.soft(leftoverChinese(words), "没有漏翻的中文").toEqual([]);
        await expectReadable(page, specimen);
      });
    });

    test.describe("英文", () => {
      test.use({ language: "en" });
      // 同一次打开量两种宽度：英文比中文长，窄屏最容易放不下
      test("文案齐全，桌面与 400 宽都放得下", async ({ page, app, backend }) => {
        await addProbe(page);
        await app.open(path, { showsLoading: specimen });
        const words = await page.evaluate(() => window.pageProbe.words());
        expect.soft(leakedCodes(words, { inEnglish: true }), "没有露出代码或没填的占位").toEqual([]);
        expect.soft(leftoverCjk(words, backend.sent), "没有漏翻的中文").toEqual([]);
        expect.soft(gluedSentences(await page.locator("body").innerText(), backend.sent), "两句之间空一格").toEqual([]);
        for (const { label, viewport } of WIDTHS) {
          await page.setViewportSize(viewport);
          await app.settled({ showsLoading: specimen });
          await test.step(label, () => expectReadable(page, specimen));
        }
      });
    });
  });
}
