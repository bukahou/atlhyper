/** 「画好了」自己等得对：机器很忙、一帧要画很久时，改了视口宽度也等到图按新宽度画完再量 */
import { paths } from "@/ui/paths";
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
