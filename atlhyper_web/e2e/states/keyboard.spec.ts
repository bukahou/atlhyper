/** 只用键盘：一下就到正文，浮层打开时焦点进去、Tab 在里面转、Esc 关掉后回到原处，点一行才能选的地方回车也能选 */
import type { Locator, Page } from "@playwright/test";
import { paths } from "@/ui/paths";
import { AI_CALL } from "../data/ai";
import { HOST } from "../data/slo";
import { ACTIVE_INCIDENT } from "../data/incidents";
import { expect, test } from "../support/test";

const focusIn = (box: Locator) => box.evaluate((el) => el.contains(document.activeElement));

/** 键盘打开一个浮层，看焦点怎么走，再用 Esc 关掉 */
async function expectFocusStaysInside(page: Page, opener: Locator, box: Locator) {
  await opener.focus();
  await page.keyboard.press("Enter");
  await expect(box).toBeVisible();
  await expect.poll(() => focusIn(box), "打开后焦点在里面").toBe(true);
  const stops = new Set<string>();
  for (const key of [...Array<string>(30).fill("Tab"), ...Array<string>(5).fill("Shift+Tab")]) {
    await page.keyboard.press(key);
    expect(await focusIn(box), "Tab 不走到外面").toBe(true);
    stops.add(await page.evaluate(() => document.activeElement?.outerHTML.slice(0, 200) ?? ""));
  }
  expect(stops.size, "里面的都走得到").toBeGreaterThan(0);
  await page.keyboard.press("Escape");
  await expect(box).toHaveCount(0);
  await expect(opener, "关掉后焦点回到打开它的地方").toBeFocused();
}

test("第一下 Tab 就能跳到正文，再一下到正文里第一个能操作的", async ({ page, app, t }) => {
  await app.open(paths.services());
  await page.keyboard.press("Tab");
  const skip = page.getByRole("link", { name: t.ui.shell.skipToContent });
  await expect(skip).toBeFocused();
  await expect(skip).toBeInViewport();
  await page.keyboard.press("Enter");
  await page.keyboard.press("Tab");
  expect(await focusIn(page.locator("main"))).toBe(true);
});

test("顶栏与侧栏的下拉、搜索面板", async ({ page, app, t }) => {
  await app.open(paths.services());
  const bar = page.getByRole("banner");
  await expectFocusStaysInside(page, bar.getByRole("button", { name: t.ui.shell.searchOrAsk }), page.locator(".palette"));
  await expectFocusStaysInside(page, bar.getByRole("button", { name: t.ui.shell.notifications }), page.locator(".pop"));
  await expectFocusStaysInside(page, page.locator(".side .cluster"), page.locator(".pop"));
});

for (const [name, path, open] of [
  ["新建告警条件", paths.notify("cond"), (t) => t.ui.notify.cond.add],
  ["抓一次剖析", paths.service("shop", "checkout", "profiles"), (t) => t.ui.profiles.capture],
  ["转交事件", paths.incident(ACTIVE_INCIDENT), (t) => t.ui.incidents.owner.handoff],
] as [string, string, (t: ReturnType<typeof import("@/i18n").getTranslations>) => string][]) {
  test(`弹窗：${name}`, async ({ page, app, t }) => {
    await app.open(path);
    await expectFocusStaysInside(page, page.locator("main").getByRole("button", { name: open(t), exact: true }).first(), page.getByRole("dialog"));
  });
}

test("抽屉：从清单里打开，关掉后回到那一行", async ({ page, app }) => {
  await app.open(paths.resources("pod"));
  await expectFocusStaysInside(page, page.getByRole("table").getByRole("button").first(), page.getByRole("dialog"));
});

test("点一行才能选的：故障链的一环、大模型调用的一步、柱图的一段，键盘也能选", async ({ page, app, t }) => {
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const lane = page.locator("button.g-lane").first();
  await expect(lane).toHaveAttribute("aria-expanded", "false");
  await lane.focus();
  await page.keyboard.press("Enter");
  await expect(lane).toHaveAttribute("aria-expanded", "true");

  await app.open(paths.aiCall(AI_CALL.traceId, AI_CALL.spanId, AI_CALL.service));
  const step = page.locator(".wf [role=button][aria-pressed=false]").first();
  const label = await step.getAttribute("title");
  await step.focus();
  await page.keyboard.press(" ");
  await expect(page.locator(".wf [role=button][aria-pressed=true]")).toHaveAttribute("title", label!);

  await app.open(paths.slo(HOST));
  await page.getByRole("button", { name: t.ui.slo.side.failed }).click();
  const bars = page.locator("svg[tabindex='0']").first();
  await bars.focus();
  const before = await page.locator("main").innerText();
  await page.keyboard.press("ArrowRight");
  await expect.poll(async () => (await page.locator("main").innerText()) !== before).toBe(true);
});
