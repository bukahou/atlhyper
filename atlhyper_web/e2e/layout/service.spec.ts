/** 服务详情的版面：没有异常时三张图在第一屏，左右两张卡不留大片空白 */
import { paths } from "@/ui/paths";
import { changes, single } from "../data/changes";
import { checkoutDetail } from "../data/services";
import { expect, test } from "../support/test";
import { contentHeights, expectOnFirstScreen, tops } from "./support";

const page = paths.service("shop", "checkout");
const RELEASES = "GET /api/v2/observe/services/{namespace}/{name}/releases";

test("没有异常：收成一行，请求量、错误率、延迟在第一屏；点开看平时的范围", async ({ page: p, app, backend, t }) => {
  const s = t.ui.services.detail;
  backend.on("GET /api/v2/observe/services/{namespace}/{name}", { ...checkoutDetail, abnormal: [] });
  await app.open(page);
  for (const title of [s.charts.rps, s.charts.error, s.charts.latency]) await expectOnFirstScreen(p, p.locator(".card.cc", { hasText: title }).first());
  const line = p.locator(".card", { hasText: s.abnormal.none });
  expect((await line.boundingBox())!.height).toBeLessThan(50);
  await line.getByRole("button").click();
  await expect(line.getByText("240 毫秒 – 305 毫秒")).toBeVisible();
});

test("有异常：排在三张图前面", async ({ page: p, app, t }) => {
  const s = t.ui.services.detail;
  await app.open(page);
  const [abnormal] = await tops(p.locator(".card", { hasText: s.abnormal.title }));
  const [chart] = await tops(p.locator(".card.cc", { hasText: s.charts.rps }));
  expect(abnormal).toBeLessThan(chart);
});

test("这段时间没有发布：写一行，不占一张卡", async ({ page: p, app, backend, t }) => {
  const r = t.ui.services.detail.releases;
  backend.on(RELEASES, { workload: "shop/deployment/checkout", sideMinutes: 30, verdictMinRequests: 100, verdictMinMinutes: 5, releases: [] });
  await app.open(page);
  await expect(p.getByText(r.none)).toBeVisible();
  await expect(p.locator(".card", { hasText: r.none })).toHaveCount(0);
});

test("调用的服务很多：先列几个，另外的点开；左右两张卡差不多高", async ({ page: p, app, backend, t }) => {
  const s = t.ui.services.detail;
  const callee = checkoutDetail.callees[1];
  const operation = checkoutDetail.operations[1];
  backend.on("GET /api/v2/observe/services/{namespace}/{name}", {
    ...checkoutDetail,
    callees: Array.from({ length: 14 }, (_, i) => ({ ...callee, name: `backend-${i}` })),
    operations: Array.from({ length: 30 }, (_, i) => ({ ...operation, name: `GET /api/v1/items/${i}` })),
  });
  const row = single(changes[1]);
  backend.on("GET /api/v2/changes", ({ query }) => {
    const rows = Array.from({ length: Number(query.get("limit")) }, (_, i) => ({ ...row, id: `chg-${i}` }));
    return { window: { minutes: 60, from: row.at, to: row.at }, filters: { kinds: [], origins: [] }, rows, total: 300, nextOffset: null };
  });
  await app.open(page);
  const card = (title: string) => p.locator(".card", { has: p.getByRole("heading", { name: title, exact: true }) });
  for (const pair of [[card(s.calls.title), card(s.operations.title)], [card(s.slow.title), card(s.changes)]]) {
    const [a, b] = await contentHeights(pair);
    expect(Math.abs(a - b), `${a} 与 ${b}`).toBeLessThan(160);
  }
  await card(s.calls.title).getByRole("button", { name: /9/ }).click();
  await expect(p.getByText("backend-13")).toBeVisible();
});
