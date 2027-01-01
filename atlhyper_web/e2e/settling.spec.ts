/** 「画好了」自己等得对：机器很忙、一帧要画很久时，改了视口宽度也等到图按新宽度画完再量；滑进来的那一下做完再量 */
import type { Page } from "@playwright/test";
import { paths } from "@/lib/paths";
import { HOST } from "./data/slo";
import { expect, test } from "./support/test";

/** 一帧要等 200 ms 才画：量宽度的回调与 requestAnimationFrame 都跟着帧走，定时器不跟 */
function slowFrames(): void {
  const nextFrame = (run: () => void) => window.setTimeout(run, 200);
  window.requestAnimationFrame = (run) => nextFrame(() => run(performance.now()));
  const Real = window.ResizeObserver;
  window.ResizeObserver = class extends Real {
    constructor(run: ResizeObserverCallback) {
      super((entries, observer) => nextFrame(() => run(entries, observer)));
    }
  };
}

test("改了视口宽度，等图按新宽度画完才算画好", async ({ page, app }) => {
  await page.addInitScript(slowFrames);
  await app.open(paths.service("shop", "checkout"));
  await page.setViewportSize({ width: 400, height: 900 });
  await app.settled();
  // 按像素画的图（SVG 的 width 就是量到的宽度）与装它的那一层一样宽；小图标的 width 是固定的，不算
  const charts = await page.locator(".chart > svg[width]").evaluateAll((all) => all.map((svg) => ({ drawn: Number(svg.getAttribute("width")), room: svg.parentElement!.clientWidth })));
  expect(charts.length).toBeGreaterThan(0);
  for (const { drawn, room } of charts) expect(drawn).toBe(room);
});

/** SLO 选中一个入口时，窄屏上详情从下面滑上来、从透明变清楚：把这一下拖成多久 */
const slideFor = (page: Page, duration: string) => page.addInitScript((d) => {
  const sheet = new CSSStyleSheet();
  sheet.replaceSync(`.slo-side.picked{animation-duration:${d}!important}`);
  addEventListener("DOMContentLoaded", () => document.adoptedStyleSheets.push(sheet));
}, duration);
const opacity = (page: Page) => page.locator(".slo-side.picked").evaluate((el) => Number(getComputedStyle(el).opacity));

test("滑上来、变清楚这种有尽头的动画，做完才算画好", async ({ page, app }) => {
  await page.setViewportSize({ width: 400, height: 860 });
  await slideFor(page, "1.2s");
  await app.open(paths.slo(HOST));
  expect(await opacity(page)).toBe(1);
});

test("一直转的（骨架、实时的那个点）没有尽头，不等", async ({ page, app }) => {
  await page.addInitScript(() => addEventListener("DOMContentLoaded", () => void document.body.animate([{ outlineOffset: "0px" }, { outlineOffset: "1px" }], { duration: 600_000, iterations: Infinity })));
  await app.open(paths.slo());
  const started = Date.now();
  await app.settled();
  expect(Date.now() - started).toBeLessThan(2_500);
});

test("动画老做不完：到了时限照旧往下量", async ({ page, app }) => {
  await page.setViewportSize({ width: 400, height: 860 });
  await slideFor(page, "600s");
  const started = Date.now();
  await app.open(paths.slo(HOST));
  expect(Date.now() - started).toBeLessThan(10_000);
  expect(await opacity(page)).toBeLessThan(1);
});
