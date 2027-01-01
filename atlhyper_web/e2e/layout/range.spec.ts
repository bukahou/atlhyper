/** 顶栏的时间范围：只在管用的页面出现；不管用的页面不出现，也不提示「超出保留期」 */
import { paths } from "@/lib/paths";
import { ACTIVE_INCIDENT } from "../data/incidents";
import { ago, DAY } from "../data/time";
import { expect, test } from "../support/test";
import type { getTranslations } from "@/i18n";

const FOLLOWS = [paths.services(), paths.serviceMap(), paths.service("shop", "checkout"), paths.errors(), paths.logs(), paths.traces(), paths.changes(), paths.aiApps(), paths.slo(), paths.node("node-2"), paths.resources("pod")];
const OWN_WINDOW = [
  paths.home(), paths.incidents(), paths.incident(ACTIVE_INCIDENT), paths.infra(), paths.capacity(), paths.resources("deployment"), paths.serviceConformance(), paths.ask(),
  paths.settings("audit"), paths.settings("ai"), paths.notify("recv"), paths.changes({ entity: "shop/deployment/checkout" }), paths.logs({ name: "checkout", namespace: "shop", env: "prod" }, { from: ago(DAY), to: ago(DAY / 2) }),
];

// 一页一条：几十页放在一条里，慢一点的机器会超过一条的时限
for (const path of FOLLOWS) {
  test(`用得上的页面有时间范围：${path}`, async ({ page: p, app, t }) => {
    await app.open(path);
    await expect(p.getByRole("banner").getByRole("group", { name: t.ui.shell.range })).toBeVisible();
  });
}
for (const path of OWN_WINDOW) {
  test(`用不上的页面没有时间范围：${path}`, async ({ page: p, app, t }) => {
    await app.open(path);
    await expect(p.getByRole("banner").getByRole("group", { name: t.ui.shell.range })).toHaveCount(0);
  });
}

test("选了 7 天、数据只留 3 天：日志页提示前面一截是空的，设置页不提示；选的范围还在", async ({ page: p, app, backend, t }) => {
  const freshness = { earliestAt: ago(3 * DAY), earliestReason: "expired" as const, clockBehindSeconds: null, intake: null, signals: [], collectorHealthy: true, headline: { status: "live" as const, at: ago(12) } };
  backend.on("GET /api/v2/observe/freshness", { message: "ok", data: freshness });
  await app.open(paths.logs());
  const week = p.getByRole("button", { name: t.ui.shell.ranges["7d"] });
  await week.click();
  await app.settled();
  const note = p.getByRole("status").filter({ hasText: "01-29" });
  await expect(note).toBeVisible();
  await p.getByRole("link", { name: t.ui.shell.settings }).click();
  await p.waitForURL(`**${paths.settings()}`);
  await app.settled();
  await expect(note).toHaveCount(0);
  await p.goBack();
  await expect(week).toHaveAttribute("aria-pressed", "true");
});

test("刚装好、才收了几分钟：说从什么时候开始收，不说过了保留期", async ({ page: p, app, backend, t }) => {
  const freshness = { earliestAt: ago(12 * 60), earliestReason: "started" as const, clockBehindSeconds: null, intake: null, signals: [], collectorHealthy: true, headline: { status: "live" as const, at: ago(12) } };
  backend.on("GET /api/v2/observe/freshness", { message: "ok", data: freshness });
  await app.open(paths.services());
  const [before, after] = t.ui.pops.rangeBeforeEarliest.started.split("{time}");
  await expect(p.getByRole("status").filter({ hasText: after })).toContainText(before);
  await expect(p.getByText(t.ui.pops.rangeBeforeEarliest.expired.split("{time}")[1])).toHaveCount(0);
});

test.describe("400 宽", () => {
  test.use({ viewport: { width: 400, height: 860 } });

  type Texts = ReturnType<typeof getTranslations>;
  const chipLabel = (t: Texts, preset: "1h" | "24h") => t.ui.states.filterChip.replace("{label}", t.ui.shell.range).replace("{value}", t.ui.shell.ranges[preset]);

  for (const path of FOLLOWS) {
    test(`顶栏放不下时现在选的写在「筛选」旁边：${path}`, async ({ page: p, app, t }) => {
      await app.open(path);
      const chip = p.getByRole("button", { name: chipLabel(t, "1h") });
      await expect(chip).toHaveCount(1);
      await expect(chip).toBeVisible();
      await expect(p.getByRole("button", { name: t.ui.states.filter, exact: true })).toHaveCount(1);
    });
  }
  for (const path of OWN_WINDOW) {
    test(`用不上的页也没有这一格：${path}`, async ({ page: p, app, t }) => {
      await app.open(path);
      await expect(p.getByRole("button", { name: chipLabel(t, "1h") })).toHaveCount(0);
    });
  }

  test("点开「筛选」第一组就是时间；改了以后换到没有筛选的页还在、还改得了", async ({ page: p, app, t }) => {
    const s = t.ui.shell;
    const group = p.getByRole("main").or(p.locator(".main")).getByRole("group", { name: s.range });
    await app.open(paths.errors());
    await expect(group).toHaveCount(0);
    await p.getByRole("button", { name: t.ui.states.filter, exact: true }).click();
    await expect(group).toBeVisible();
    expect(await p.locator(".fbar-groups .fgroup").first().getAttribute("aria-label")).toBe(s.range);
    await group.getByRole("button", { name: s.ranges["24h"] }).click();
    await app.settled();
    await expect(p.getByRole("button", { name: chipLabel(t, "24h") })).toBeVisible();

    await app.open(paths.service("shop", "checkout")); // 换到没有筛选的页：选的还在，这一页也看得到、改得了
    await p.getByRole("button", { name: chipLabel(t, "24h") }).click();
    await group.getByRole("button", { name: s.rangeCustom }).click();
    await expect(p.getByRole("heading", { name: t.ui.pops.rangeTitle })).toBeVisible();
  });
});

test("宽屏的筛选里不另出一份时间", async ({ page: p, app, t }) => {
  await app.open(paths.errors());
  await expect(p.getByRole("group", { name: t.ui.shell.range })).toHaveCount(1);
});
