/** 版面用例的量法：元素画在哪、是不是整个在第一屏里 */
import { expect, type Locator, type Page } from "@playwright/test";

/** 每个匹配到的元素的上沿，从上到下 */
export async function tops(items: Locator): Promise<number[]> {
  return Promise.all((await items.all()).map(async (l) => (await l.boundingBox())!.y));
}

/** 整个在第一屏里（不用滚动就看得全） */
export async function expectOnFirstScreen(page: Page, item: Locator) {
  const box = await item.boundingBox();
  expect(box, "画出来了").not.toBeNull();
  expect(box!.y + box!.height, "不用滚动就看得全").toBeLessThanOrEqual(page.viewportSize()!.height);
}

/** 左右并排的两张卡，内容各占多高（卡片本身会被拉成一样高，要量里面的） */
export async function contentHeights(cards: Locator[]): Promise<number[]> {
  return Promise.all(cards.map((c) => c.evaluate((el) => {
    const inner = Array.from(el.querySelectorAll("*")).filter((x) => x.getClientRects().length > 0);
    return Math.max(...inner.map((x) => x.getBoundingClientRect().bottom)) - el.getBoundingClientRect().top;
  })));
}
