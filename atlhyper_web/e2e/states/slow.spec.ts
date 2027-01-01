/** 查得久的时候：等过一秒写明在查多长的一段，数据一到就换成内容；一秒内就好的不闪这句话 */
import { paths } from "@/lib/paths";
import { windowText } from "@/lib/format/time";
import { fill } from "@/lib/format/template";
import { servicesData } from "../data/services";
import { expect, test } from "../support/test";

test.beforeEach(({ page }) => page.addInitScript(() => localStorage.setItem("atlhyper-ui-range", "7d")));

test("选 7 天、服务列表还没回来：说在查 7 天的数据；回来之后是列表", async ({ page, backend, t }) => {
  let release = () => {};
  const held = new Promise<void>((resolve) => { release = resolve; });
  const rows = servicesData["GET /api/v2/observe/services"];
  backend.on("GET /api/v2/observe/services", async () => {
    await held;
    return rows;
  });
  await page.goto(paths.services());
  const waiting = page.getByRole("status").getByText(fill(t.ui.states.loadingRange, { span: windowText(7 * 86400, t.ui.time.span) }));
  await expect(waiting).toBeVisible();
  release();
  await expect(page.getByRole("link", { name: /checkout/ }).first()).toBeVisible();
  await expect(waiting).toHaveCount(0);
});

test("一秒内就好的不写这句话", async ({ page, app, t }) => {
  const seen: string[] = [];
  await page.exposeFunction("noteWaiting", (text: string) => seen.push(text));
  await page.addInitScript(() => {
    const note = (window as unknown as { noteWaiting: (text: string) => void }).noteWaiting;
    new MutationObserver(() => document.querySelectorAll('main [aria-busy="true"] [role="status"]').forEach((e) => note(e.textContent ?? ""))).observe(document, { childList: true, subtree: true });
  });
  await app.open(paths.services());
  await expect(page.getByRole("link", { name: /checkout/ }).first()).toBeVisible();
  expect(seen, t.ui.states.loadingRange).toEqual([]);
});
