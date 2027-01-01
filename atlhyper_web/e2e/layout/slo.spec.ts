/** SLO：最紧的在前，点一行右边当场换；只有探测的网址也在表里；窄屏时详情从下面滑上来 */
import type { Page } from "@playwright/test";
import calmLine from "../data/generated/slo-line-calm.json";
import { calmSlo, HOST, probeOf, sloData, withDomain } from "../data/slo";
import type { Schemas } from "../support/routes";
import { expect, test } from "../support/test";
import { expectFits } from "../support/fits";
import { addProbe } from "../support/page-checks";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import type { UiTranslations } from "@/types/i18n-ui";

const LIST = "GET /api/v2/slo/domains/v2";
const list = sloData[LIST];
const PROBED_ONLY = "admin.example.com";
const table = (p: Page, s: UiTranslations["slo"]) => p.getByRole("table", { name: s.table.title });
const rowOf = (p: Page, s: UiTranslations["slo"], host: string) => table(p, s).locator(".tr-btn", { hasText: host });

test("没达标的在前，没有请求、也没有探测的收成一行，点开才列", async ({ page: p, app, t }) => {
  const s = t.ui.slo;
  await app.open(paths.slo());
  const rows = table(p, s).locator(".tr-btn");
  await expect(rows).toHaveCount(6);
  await expect(rows.nth(0)).toContainText(HOST);
  await expect(rows.nth(0)).toContainText(s.status.critical);
  await expect(rows.nth(0)).toContainText(s.budgetExhausted);
  await expect(rows.nth(1)).toContainText(s.status.warning);
  await expect(rows.nth(2)).not.toContainText(s.status.critical);
  await p.getByRole("button", { name: fill(s.table.quiet, { n: 1 }) }).click();
  await expect(rows).toHaveCount(7);
});

test("没点名时右边是第一个；点一行，右边当场换成它，地址跟着变", async ({ page: p, app, t }) => {
  const s = t.ui.slo;
  await app.open(paths.slo());
  const side = p.locator(".slo-side");
  await expect(side.getByRole("heading", { level: 2 })).toHaveText(HOST);
  await expect(side).toContainText(fill(s.side.outlook.exhausted, { over: "2,227" }));
  await expect(rowOf(p, s, HOST)).toHaveAttribute("aria-pressed", "true");
  await rowOf(p, s, "api.example.com").click();
  await expect(side.getByRole("heading", { level: 2 })).toHaveText("api.example.com");
  await expect(side).toBeInViewport({ ratio: 0.6 });
  await expect(side).toContainText("99.97%");
  await expect(rowOf(p, s, HOST)).toHaveAttribute("aria-pressed", "false");
  await expect(p).toHaveURL(new RegExp(`host=${encodeURIComponent("api.example.com")}`));
});

test("有请求、说得出好坏的网址：没填检查地址只在右边说，名字下面不写；背后一个请求都没读到的写成一句话", async ({ page: p, app, backend, t }) => {
  const s = t.ui.slo;
  const host = "api.example.com";
  const d = list.domains.find((x) => x.domain === host)!;
  const unverified = { ...probeOf(PROBED_ONLY), host };
  backend.on(LIST, withDomain(host, { probe: unverified, probeInList: false }));
  await app.open(paths.slo(host));
  await expect(rowOf(p, s, host)).toContainText("99.97%");
  await expect(rowOf(p, s, host)).not.toContainText(s.probes.tags.unverified);
  await expect(p.locator(".slo-probe")).toContainText(s.probes.tags.unverified);

  const nothing = { window: "7d" as const, included: 0, expected: 1, missing: [{ serviceKey: "shop-web-80", namespace: "shop", serviceName: "web", reason: "no_samples" as const }], basis: "observed_backends" as const, unattributed: 0 };
  backend.on(LIST, withDomain(host, { targetCoverage: nothing, coverage: { ...nothing, window: "1h" } }));
  await app.open(paths.slo(host));
  await expect(p.locator(".slo-side")).toContainText(fill(s.coverage.none, { scope: fill(s.coverage.scopeTarget, { days: d.target.windowDays }), services: "web" }));
  await expect(p.locator(".slo-side .mnote", { hasText: "web" })).toHaveCount(1);
  await expect(rowOf(p, s, host)).not.toContainText("0/1");
});

test("只有探测、没有请求的网址：表里看得到，点开有从外面打开的结果，不给没有数的读数与按钮", async ({ page: p, app, t }) => {
  const s = t.ui.slo;
  const u = s.probes.unverified;
  await app.open(paths.slo());
  const row = rowOf(p, s, PROBED_ONLY);
  await expect(row).toContainText(s.table.noRequests);
  await expect(row).toContainText(s.probes.tags.unverified);
  await row.click();
  const side = p.locator(".slo-side");
  await expect(side).toContainText(fill(s.side.outlook.no_requests, { target: "7 天" }));
  await expect(side.getByText(fill(u.note, { path: "/", code: 404 }))).toBeVisible();
  await expect(side.locator(".slo-probe .bars i.crit")).toHaveCount(0);
  for (const name of [s.side.failed, s.side.evidence]) await expect(side.getByRole("button", { name })).toHaveCount(0);
  await side.getByRole("button", { name: u.fill, exact: true }).click();
  await expect(p.getByRole("combobox", { name: s.probes.modal.host })).toHaveValue(PROBED_ONLY);
});

test("不在集群路由里的网址：改探测时照实说改不了，不换成别的网址", async ({ page: p, app, backend, t }) => {
  const s = t.ui.slo;
  const config = sloData["GET /api/v2/probes/config"];
  backend.on("GET /api/v2/probes/config", { ...config, items: config.items.filter((it) => it.host !== PROBED_ONLY) });
  await app.open(paths.slo(PROBED_ONLY));
  await p.getByRole("button", { name: s.probes.unverified.fill, exact: true }).click();
  await expect(p.getByRole("dialog")).toContainText(fill(s.probes.modal.notListed, { host: PROBED_ONLY }));
  await expect(p.getByRole("combobox", { name: s.probes.modal.host })).toHaveCount(0);
  await expect(p.getByRole("button", { name: s.target.edit })).toHaveCount(0);
});

test("改目标时表重新排过、右边换了别的网址：存的还是点开时的那个", async ({ page: p, app, backend, t }) => {
  const s = t.ui.slo;
  let saved: unknown = null;
  backend.on("PUT /api/v2/slo/targets", ({ body }) => { saved = body; return { status: "ok" as const }; });
  await app.open(paths.slo());
  await p.locator(".slo-side").getByRole("button", { name: s.target.edit }).click();
  const dialog = p.getByRole("dialog");
  await expect(dialog).toContainText(HOST);
  backend.on(LIST, { ...list, domains: [...list.domains].reverse() });
  await p.clock.fastForward("00:35");
  await expect(p.locator(".slo-side").getByRole("heading", { level: 2 })).not.toHaveText(HOST);
  await dialog.getByRole("button", { name: s.target.save }).click();
  await expect.poll(() => saved).toMatchObject({ host: HOST });
});

test("从外面打不开的：最前面那个点是红的，耗时的走势先开着", async ({ page: p, app, backend, t }) => {
  const s = t.ui.slo;
  backend.on(LIST, withDomain("docs.example.com", { probe: { ...probeOf("docs.example.com"), state: "down", tag: "unreachable", consecutiveFailures: 4 }, probeInList: true }));
  await app.open(paths.slo("docs.example.com"));
  const row = rowOf(p, s, "docs.example.com");
  await expect(row).toContainText(s.probes.tags.unreachable);
  await expect(row.locator(".dot.crit")).toBeVisible();
  await expect(p.locator(".slo-probe").getByRole("button", { name: s.probes.series })).toHaveAttribute("aria-expanded", "true");
});

test("失败的请求、依据点开才取，换一个网址看时照样开着", async ({ page: p, app, backend, t }) => {
  const s = t.ui.slo;
  const asked: string[] = [];
  backend.on("GET /api/v2/slo/domains/errors", ({ query }) => { asked.push(query.get("host") ?? ""); return sloData["GET /api/v2/slo/domains/errors"]; });
  await app.open(paths.slo());
  const side = p.locator(".slo-side");
  await expect(side.getByText(s.errors.title)).toHaveCount(0);
  expect(asked).toEqual([]);
  await side.getByRole("button", { name: s.side.failed }).click();
  await expect(side.getByText(s.errors.title)).toBeVisible();
  await expect(side.getByRole("link", { name: fill(s.errors.toErrors, { service: "web" }) })).toBeVisible();
  await side.getByRole("button", { name: s.side.evidence }).click();
  for (const title of [s.detail.budget, s.detail.latency, s.detail.codes]) await expect(side.getByRole("heading", { name: title, exact: true })).toBeVisible();
  await rowOf(p, s, "api.example.com").click();
  await expect(side.getByText(s.errors.title)).toBeVisible();
  await expect.poll(() => [...new Set(asked)]).toEqual([HOST, "api.example.com"]);
});

test("都达标时：一句话说几个，没有红黄的标签；这些数怎么算的收在「？」里", async ({ page: p, app, backend, t }) => {
  const s = t.ui.slo;
  backend.on(LIST, calmSlo);
  backend.on("GET /api/v2/insights/slo", calmLine as Schemas["Insight"]);
  await app.open(paths.slo());
  await expect(p.locator(".slo-head")).toContainText("3 个网址都达标");
  await expect(p.locator(".slo-head .dot.ok")).toBeVisible();
  await expect(table(p, s).locator(".tag")).toHaveCount(0);
  await expect(table(p, s).locator(".tr-btn").first()).toContainText("api.example.com"); // 剩得最少的在前
  await expect(p.getByText("4xx 是调用方的问题，不算失败")).toHaveCount(0);
  await p.getByRole("button", { name: s.help.open }).click();
  await expect(p.getByRole("dialog")).toContainText("4xx 是调用方的问题，不算失败");
});

test("从外面打开的结果没取到：入口照列，右边写没取到，不说成没有探测", async ({ page: p, app, backend, t }) => {
  const s = t.ui.slo;
  backend.on(LIST, { ...list, probes: { unread: "timeout", reason: "" }, domains: list.domains.map((d) => ({ ...d, probe: null })) });
  await app.open(paths.slo());
  await expect(rowOf(p, s, HOST)).toBeVisible();
  await expect(p.locator(".slo-probe")).toContainText(s.probes.unread.timeout);
  await rowOf(p, s, "docs.example.com").click();
  await expect(p.getByText(s.probes.notProbed)).toHaveCount(0);
});

test("只开了 http 的网址：证书一栏写没有证书，不标黄", async ({ page: p, app, backend, t }) => {
  const s = t.ui.slo;
  const it = probeOf(HOST);
  backend.on(LIST, withDomain(HOST, { probe: { ...it, cert: null, last: { ...it.last!, scheme: "http" } } }));
  await app.open(paths.slo());
  const probe = p.locator(".slo-probe");
  await expect(probe).toContainText(s.probes.noCertHTTP);
  await expect(probe).toContainText(s.probes.tags.reachable);
  await expect(probe.locator(".over")).toHaveCount(0);
});

test("刚装好、数据还太少的网址：写数据还太少，不写没达标、已用完", async ({ page: p, app, backend, t }) => {
  const s = t.ui.slo;
  backend.on(LIST, withDomain(HOST, { status: "unknown", missed: [], errorBudgetRemaining: null, budget: undefined, partialData: { spanSeconds: 600, enough: false }, outlook: { code: "too_early", left: 0, over: 0, seconds: 0, tone: "unknown" } }));
  await app.open(paths.slo(HOST));
  const row = rowOf(p, s, HOST);
  await expect(row).toContainText(s.tooEarly);
  await expect(row).not.toContainText(s.status.critical);
  await expect(p.getByText(s.budgetExhausted)).toHaveCount(0);
  await expect(p.locator(".slo-outlook")).toContainText("10 分钟");
});

test.describe("手机宽度", () => {
  test.use({ viewport: { width: 390, height: 844 } });
  test("没点时不出现，点一行从下面滑上来、看得到，关得掉", async ({ page: p, app, t }) => {
    const s = t.ui.slo;
    await addProbe(p);
    await app.open(paths.slo());
    const side = p.locator(".slo-side");
    await expect(rowOf(p, s, HOST)).toBeVisible();
    await expect(side).toBeHidden();
    await rowOf(p, s, "api.example.com").click();
    await expect(side.getByRole("heading", { level: 2 })).toHaveText("api.example.com");
    await expect(side.locator(".slo-now")).toBeInViewport({ ratio: 1 });
    await expectFits(p);
    // 弹窗在最上面一层，不被这一块或顶栏盖住
    for (const name of [s.target.edit, s.probes.edit]) {
      await side.getByRole("button", { name }).click();
      await expect(p.getByRole("dialog")).toBeVisible();
      expect(await p.evaluate(() => document.elementFromPoint(12, 12)?.className)).toContain("scrim");
      await p.keyboard.press("Escape");
      await expect(p.getByRole("dialog")).toHaveCount(0);
    }
    await side.getByRole("button", { name: t.ui.common.close }).click();
    await expect(side).toBeHidden();
  });
});

for (const language of ["zh", "ja", "en"] as const) {
  test.describe(language, () => {
    test.use({ language });
    test("字宽半个像素的机器上，几种宽度下表里都没有被截掉的，也不用横着滚", async ({ page: p, app, t }) => {
      await app.open(paths.slo());
      await expect(table(p, t.ui.slo).locator(".tr-btn")).toHaveCount(6);
      await p.locator("main").evaluate((el) => { el.style.letterSpacing = "0.5px"; });
      for (const width of [1920, 1440, 1401, 1400, 1280, 1271, 1180, 1101, 1000, 801, 760, 680, 640, 390]) {
        await p.setViewportSize({ width, height: 900 });
        const cut = await table(p, t.ui.slo).evaluate((tbl) => {
          const box = tbl.parentElement!;
          const cells = [...tbl.querySelectorAll<HTMLElement>(".tr > span, .slo-entry b")].filter((c) => c.offsetWidth > 0 && c.scrollWidth > c.clientWidth + 1).map((c) => c.innerText.replaceAll("\n", " "));
          return [...(box.scrollWidth > box.clientWidth + 1 ? [`表宽 ${box.scrollWidth}，放得下 ${box.clientWidth}`] : []), ...cells];
        });
        expect.soft(cut, `${width} 宽`).toEqual([]);
      }
    });
  });
}
