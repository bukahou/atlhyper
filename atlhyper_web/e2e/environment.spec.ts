/** 环境体检：缺什么、为什么、怎么开；总览那一条；几页空着时直接说原因；设置里每个集群一行 */
import { paths } from "@/ui/paths";
import { FRESH_K3S, TRAEFIK } from "./data/environment";
import { servicesData } from "./data/services";
import { CLUSTER, sessionData } from "./data/session";
import { sloData } from "./data/slo";
import { expect, test } from "./support/test";
import { expectFits } from "./support/fits";
import { addProbe } from "./support/page-checks";

const BLOCKED = "shop.example.com";
const REASONS = {
  slo: { text: { code: "environment.ingress.not_yet" as const, params: { kinds: ["ingress-nginx"] } }, steps: false },
  logs: { text: { code: "environment.logs.off" as const, params: {} }, steps: true },
  services: { text: { code: "environment.traces.none" as const, params: {} }, steps: true },
};

test.describe("刚在一台 k3s 上装好", () => {
  test.beforeEach(({ backend }) => backend.on("GET /api/v2/environment", FRESH_K3S));

  test("四类各在各的一块；要做的给得出能复制的一行，nginx 没开指标的给它自己的那条命令", async ({ page, app, t }) => {
    const e = t.ui.environment;
    await app.open(paths.environment());
    await expect(page.getByRole("heading", { level: 1 })).toContainText(CLUSTER);
    for (const title of [e.sections.todo, e.sections.attention, e.sections.fine, e.sections.absent]) await expect(page.getByRole("heading", { level: 2, name: title })).toBeVisible();
    await expect(page.getByRole("heading", { level: 2, name: e.sections.unknown })).toHaveCount(0);
    const logs = page.locator('[data-key="logs"]');
    await expect(logs.locator("code")).toContainText("--set agent.containerLogs.namespaces='{shop}'");
    await expect(logs.getByRole("link")).toHaveAttribute("href", /README.*#/);
    await expect(page.locator('[data-key="traces"] code')).toContainText("OTEL_EXPORTER_OTLP_ENDPOINT=");
    const ingress = page.locator('[data-key="ingress_requests"]');
    await expect(ingress).toContainText("ingress-nginx");
    await expect(ingress.locator("code")).toContainText("--set controller.metrics.enabled=true");
    await expect(ingress.getByRole("link")).toHaveAttribute("href", /README.*#/);
  });

  test("从外面打得开：点一下就记下，重新判过之后那一条没有了", async ({ page, app, t, backend }) => {
    let confirmed: unknown = null;
    backend.on("PUT /api/v2/probes/outside/{host}", ({ params, body }) => {
      confirmed = { host: params.host, ...body };
      backend.on("GET /api/v2/environment", { ...FRESH_K3S, attention: FRESH_K3S.attention.filter((i) => i.key !== "inside_blocked") });
      return undefined;
    });
    await app.open(paths.environment());
    await page.getByRole("button", { name: BLOCKED }).click();
    await expect(page.locator('[data-key="inside_blocked"]')).toHaveCount(0);
    expect(confirmed).toEqual({ host: BLOCKED, clusterId: CLUSTER, reachable: true });
    await expect(page.locator('[data-key="logs"]')).toContainText(t.ui.environment.names.logs);
  });

  for (const language of ["zh", "ja", "en"] as const) {
    test.describe(language, () => {
      test.use({ language });
      test("400 宽放得下：命令折行，不撑出横向滚动", async ({ page, app }) => {
        await addProbe(page);
        await page.setViewportSize({ width: 400, height: 860 });
        await app.open(paths.environment());
        await expect(page.locator('[data-key="logs"] code')).toBeVisible();
        await expectFits(page);
      });
    });
  }

  test.describe("没登录", () => {
    test.use({ viewer: "guest" });
    test("看得到缺什么；确认要登录，按钮是锁着的", async ({ page, app }) => {
      await app.open(paths.environment());
      await expect(page.locator('[data-key="logs"] code')).toBeVisible();
      await expect(page.locator('[data-key="inside_blocked"] button')).toHaveCount(0);
      await expect(page.locator('[data-key="inside_blocked"] .locked')).toContainText(BLOCKED);
    });
  });
});

test.describe("入口的几种说法", () => {
  test.beforeEach(({ backend }) => backend.on("GET /api/v2/environment", TRAEFIK));

  for (const language of ["zh", "ja", "en"] as const) {
    test.describe(language, () => {
      test.use({ language });
      test("连不上的、直接应用清单装的、认不出的后端、估出来的 P95 各说各的，400 宽放得下", async ({ page, app, t }) => {
        await addProbe(page);
        await page.setViewportSize({ width: 400, height: 860 });
        await app.open(paths.environment());
        const other = page.locator('[data-key="ingress_requests_other"]');
        await expect(other.locator("code")).toContainText("--enable-metrics=true");
        await expect(other).toContainText(t.ui.environment.argumentHint);
        await expect(page.locator('[data-key="ingress_backends"]')).toContainText("legacy@file");
        await expect(page.locator('[data-key="ingress_coarse"]')).toContainText(t.ui.environment.names.ingress_coarse);
        await expectFits(page);
      });
    });
  }

  // 一行三格：四样、五样时最后一行排不满，六样正好
  for (const rows of [4, 5, 6]) {
    test(`都正常有 ${rows} 样：最后一行由最后一格占满，没有空着的一块`, async ({ page, app, backend }) => {
      backend.on("GET /api/v2/environment", { ...TRAEFIK, fine: TRAEFIK.fine.slice(0, rows) });
      await page.setViewportSize({ width: 1280, height: 900 });
      await app.open(paths.environment());
      const grid = page.locator(".env-fine");
      await expect(grid.locator("> div")).toHaveCount(rows);
      const [box, last] = await Promise.all([grid.boundingBox(), grid.locator("> div").last().boundingBox()]);
      expect(Math.abs(box!.x + box!.width - (last!.x + last!.width))).toBeLessThanOrEqual(2);
    });
  }
});

test.describe("总览最上面那一条", () => {
  const notice = { items: ["logs" as const, "traces" as const], canDismiss: true };

  test("没有要做的不出现", async ({ page, app }) => {
    await app.open(paths.home());
    await expect(page.locator(".env-bar")).toHaveCount(0);
  });

  test("说有几样、哪几样；先不管记下之后不再出现", async ({ page, app, t, backend }) => {
    let sent: unknown = null;
    backend.on("GET /api/v2/environment/brief", { notice, reasons: {} });
    backend.on("PUT /api/v2/environment/dismissed", ({ body }) => {
      sent = body;
      backend.on("GET /api/v2/environment/brief", { notice: null, reasons: {} });
      return undefined;
    });
    await app.open(paths.home());
    const bar = page.locator(".env-bar");
    await expect(bar).toContainText(t.ui.environment.names.traces);
    await expect(bar.getByRole("link")).toHaveAttribute("href", paths.environment());
    await bar.getByRole("button", { name: t.ui.environment.dismiss }).click();
    await expect(bar).toHaveCount(0);
    expect(sent).toEqual({ clusterId: CLUSTER, items: ["logs", "traces"] });
  });

  test("没登录的看得到，没有「先不管」", async ({ page, app, backend }) => {
    backend.on("GET /api/v2/environment/brief", { notice: { ...notice, canDismiss: false }, reasons: {} });
    await app.open(paths.home());
    await expect(page.locator(".env-bar")).toBeVisible();
    await expect(page.locator(".env-bar button")).toHaveCount(0);
  });
});

test.describe("几页空着时直接说原因", () => {
  test.beforeEach(({ backend }) => backend.on("GET /api/v2/environment/brief", { notice: null, reasons: REASONS }));

  test("SLO：有域名、没有请求数据时，不只写「没有请求」", async ({ page, app }) => {
    await app.open(paths.slo());
    const why = page.locator(".env-why").first();
    await expect(why).toContainText("ingress-nginx");
    await expect(why.getByRole("link")).toHaveAttribute("href", paths.environment());
  });

  test("日志、服务：从来没有过数据时说为什么没有、去哪里开", async ({ page, app, t, backend }) => {
    const fresh = sessionData["GET /api/v2/observe/freshness"];
    backend.on("GET /api/v2/observe/freshness", { ...fresh, data: { ...fresh.data, signals: fresh.data.signals.map((s) => (s.signal === "logs" || s.signal === "traces" ? { ...s, status: "absent" as const, lastDataAt: undefined } : s)) } });
    backend.on("GET /api/v2/observe/services", { ...servicesData["GET /api/v2/observe/services"], items: [], untraced: [] });
    await app.open(paths.services());
    await expect(page.locator(".env-why").first()).toContainText(t.ui.environment.words["environment.traces.none"]);
    await expect(page.locator(".env-why a").first()).toHaveText(t.ui.environment.reasonOpen);
  });
});

test("设置 · 集群：每个集群一行，写着几件要留意，点了去那一页", async ({ page, app, t }) => {
  await app.open(paths.settings("clusters"));
  const e = t.ui.environment;
  await expect(page.getByText(e.title, { exact: false }).first()).toBeVisible();
  await page.getByRole("button", { name: t.ui.clusters.openEnvironment }).first().click();
  await expect(page).toHaveURL(new RegExp(`${paths.environment()}$`));
});

test("都有数据时 SLO 页不多说一句", async ({ page, app }) => {
  await app.open(paths.slo());
  await expect(page.getByText(sloData["GET /api/v2/slo/domains/v2"].domains[0].domain).first()).toBeVisible();
  await expect(page.locator(".env-why")).toHaveCount(0);
});
