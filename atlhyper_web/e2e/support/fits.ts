/** 横着不滚、没有字被切掉、不互相盖住（用例先 addProbe）。浮在底部的提示本来就盖着页面，等它收起再量 */
import type { Page } from "@playwright/test";
import { expect } from "./test";

export async function expectFits(page: Page): Promise<void> {
  await expect(page.locator("[data-sonner-toast]")).toHaveCount(0, { timeout: 8_000 });
  const layout = await page.evaluate(() => {
    const p = window.pageProbe;
    return { sideways: p.sideways(), cut: p.cut(), spilling: p.spilling(), overlapping: p.overlapping() };
  });
  expect.soft(layout, "放得下").toEqual({ sideways: [], cut: [], spilling: [], overlapping: [] });
}
