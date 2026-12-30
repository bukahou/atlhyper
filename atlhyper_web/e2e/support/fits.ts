/** 横着不滚、没有字被切掉、不互相盖住（用例先 addProbe）。浮在底部的提示本来就盖着页面，等它收起再量 */
import type { Page } from "@playwright/test";
import { expect } from "./test";

/** 窗口刚变窄时图还是原来的宽度，下一次排版才跟上：放不下时隔一会儿再量，到这么久还放不下才算 */
const SETTLE_MS = 3_000;

export async function expectFits(page: Page): Promise<void> {
  await expect(page.locator("[data-sonner-toast]")).toHaveCount(0, { timeout: 8_000 });
  const measure = () =>
    page.evaluate(() => {
      const p = window.pageProbe;
      return { sideways: p.sideways(), cut: p.cut(), spilling: p.spilling(), overlapping: p.overlapping() };
    });
  await expect
    .configure({ soft: true })
    .poll(measure, { message: "放得下", timeout: SETTLE_MS })
    .toEqual({ sideways: [], cut: [], spilling: [], overlapping: [] });
}
