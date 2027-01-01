/** 环境在最上面选一次，每一页跟着；事件一直列全部 */
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { devInTrouble, manyApps } from "./data/identity";
import { incidentsData } from "./data/incidents";
import type { FakeBackend } from "./support/backend";
import { all } from "./support/many";
import { expect, test } from "./support/test";

/** 这一页发出的几个请求各带的是哪一组环境（没带写「全部」） */
const asked = (backend: FakeBackend, key: string) => [...new Set(backend.calls.filter((c) => c.key === key).map((c) => c.query.env_group ?? (c.body as { env_group?: string } | undefined)?.env_group ?? "全部"))];

const PAGES: [string, string, string[]][] = [
  ["服务", paths.services(), ["GET /api/v2/observe/services", "GET /api/v2/insights/services"]],
  ["依赖图", paths.serviceMap(), ["GET /api/v2/insights/map"]],
  ["链路", paths.traces(), ["GET /api/v2/observe/traces/operations"]],
  ["日志", paths.logs(), ["GET /api/v2/observe/logs/histogram", "POST /api/v2/observe/logs/query", "GET /api/v2/errors"]],
  ["错误", paths.errors(), ["GET /api/v2/errors", "GET /api/v2/insights/errors"]],
  ["SLO", paths.slo(), ["GET /api/v2/slo/domains/v2", "GET /api/v2/insights/slo"]],
];

test("没选过看正式，每一页发出去的都是这一组；换一个，每一页都跟着换，刷新、换页还记得", async ({ page, app, backend, t }) => {
  test.slow();
  all(backend, manyApps);
  const s = t.ui.identity;
  const pick = page.getByRole("group", { name: s.pick });
  for (const [name, path, keys] of PAGES) {
    backend.calls.length = 0;
    await app.open(path);
    await expect(pick.getByRole("button", { name: s.groups.production }), name).toHaveAttribute("aria-pressed", "true");
    for (const key of keys) await expect.poll(() => asked(backend, key), { message: `${name} ${key}` }).toEqual(["production"]);
  }
  await pick.getByRole("button", { name: s.groups.dev }).click();
  for (const [name, path, keys] of PAGES) {
    backend.calls.length = 0;
    await app.open(path);
    await expect(pick.getByRole("button", { name: s.groups.dev }), name).toHaveAttribute("aria-pressed", "true");
    for (const key of keys) await expect.poll(() => asked(backend, key), { message: `${name} ${key}` }).toEqual(["dev"]);
  }
  await pick.getByRole("button", { name: s.all }).click();
  await expect.poll(() => asked(backend, "GET /api/v2/slo/domains/v2")).toEqual(["dev", "全部"]);
});

test("别人发来的链接带着环境：照链接的，上面显示出来；自己选过的不变", async ({ page, app, backend, t }) => {
  all(backend, manyApps);
  const s = t.ui.identity;
  const pick = page.getByRole("group", { name: s.pick });
  await app.open(paths.errors({ name: "shop-media-dev", namespace: "shop-dev", env: "dev" }));
  await expect(pick.getByRole("button", { name: s.groups.dev })).toHaveAttribute("aria-pressed", "true");
  await expect.poll(() => asked(backend, "GET /api/v2/errors")).toEqual(["dev"]);
  await app.open(paths.errors());
  await expect(pick.getByRole("button", { name: s.groups.production })).toHaveAttribute("aria-pressed", "true");
});

test("在页面里点带着环境的链接：当场就按它查，不先按记着的查一遍", async ({ page, app, backend, t }) => {
  all(backend, manyApps);
  const s = t.ui.identity;
  const pick = page.getByRole("group", { name: s.pick });
  await app.open(paths.services());
  await pick.getByRole("button", { name: s.groups.dev }).click();
  await page.locator(".app-block").getByRole("link").first().click();
  // 服务详情的「看链路」带着这个服务的环境（正式）
  await page.locator("main").getByRole("link", { name: t.ui.services.detail.traces }).first().click();
  await expect(pick.getByRole("button", { name: s.groups.production })).toHaveAttribute("aria-pressed", "true");
  await expect.poll(() => asked(backend, "GET /api/v2/observe/traces/operations")).toEqual(["production"]);
  // 之后自己点的算数，哪怕地址里还带着
  await pick.getByRole("button", { name: s.groups.dev }).click();
  await expect.poll(() => asked(backend, "GET /api/v2/observe/traces/operations")).toEqual(["production", "dev"]);
});

test("事件一直列全部环境、写明是哪个环境的；那一排变灰、说一句；别的环境有没好的，按钮上标着", async ({ page, app, backend, t }) => {
  all(backend, devInTrouble);
  const list = incidentsData["GET /api/v2/aiops/incidents"];
  backend.on("GET /api/v2/aiops/incidents", (request) => {
    const reply = list(request);
    return { ...reply, data: reply.data.map((x, i) => ({ ...x, envGroup: i === 0 ? "dev" : "production" })) };
  });
  await app.open(paths.incidents());
  const rows = page.locator(".g-ev:not(.hd)");
  await expect(rows.nth(0).locator(".env")).toHaveText(t.ui.identity.groups.dev);
  await expect(rows.nth(1).locator(".env")).toHaveText(t.ui.identity.groups.production);
  const s = t.ui.identity;
  await expect(page.getByRole("group", { name: s.pick }), "选不了环境：不列一排按不动的按钮").toHaveCount(0);
  await expect(page.locator(".top").getByText(s.every, { exact: true })).toBeVisible();
  expect(backend.calls.filter((c) => c.key.includes("incidents")).every((c) => c.query.env_group === undefined)).toBe(true);
});

test("只有一组环境的集群：没有这一排，也不筛", async ({ page, app, backend, t }) => {
  await app.open(paths.services());
  await expect(page.getByRole("table", { name: "shop", exact: true })).toBeVisible();
  await expect(page.getByRole("group", { name: t.ui.identity.pick })).toHaveCount(0);
  expect(asked(backend, "GET /api/v2/observe/services")).toEqual(["全部"]);
});

test("不分环境的页：顶栏没有这一排，也不写一句", async ({ page, app, backend, t }) => {
  all(backend, manyApps);
  const s = t.ui.identity;
  await app.open(paths.services());
  await expect(page.getByRole("group", { name: s.pick }), "这个集群有几组环境").toBeVisible();
  for (const path of [paths.infra(), paths.environment(), paths.service("shop", "checkout")]) {
    await app.open(path);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await expect(page.locator(".top").getByRole("group", { name: s.pick })).toHaveCount(0);
    await expect(page.locator(".top .env-every")).toHaveCount(0);
  }
});

test.describe("手机宽度", () => {
  test.use({ viewport: { width: 390, height: 800 } });
  test("在「筛选」里选环境，选了什么写在旁边", async ({ page, app, backend, t }) => {
    all(backend, manyApps);
    const s = t.ui.identity;
    await app.open(paths.services());
    const chip = (group: string) => page.getByRole("button", { name: fill(t.ui.states.filterChip, { label: t.ui.services.env.switchLabel, value: group }) });
    await chip(s.groups.production).click();
    await page.getByRole("group", { name: s.pick }).getByRole("button", { name: s.groups.dev }).click();
    await expect(chip(s.groups.dev)).toBeVisible();
    await expect.poll(() => asked(backend, "GET /api/v2/observe/services")).toEqual(["production", "dev"]);
  });
});
