/** 横着不滚、没有字被切掉、不互相盖住（用例先 addProbe） */
import type { Page } from "@playwright/test";
import { expect } from "./test";

export async function expectFits(page: Page): Promise<void> {
  const layout = await page.evaluate(() => {
    const p = window.pageProbe;
    return { sideways: p.sideways(), cut: p.cut(), spilling: p.spilling(), overlapping: p.overlapping() };
  });
  expect.soft(layout, "放得下").toEqual({ sideways: [], cut: [], spilling: [], overlapping: [] });
}
