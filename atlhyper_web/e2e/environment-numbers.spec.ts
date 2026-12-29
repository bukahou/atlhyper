/** 环境不一样时数字怎么说：应用只送来一部分链路、从集群里面连不上自己的域名、k3s 不用 etcd */
import { paths } from "@/ui/paths";
import { fill } from "@/ui/format/template";
import { infraData } from "./data/infra";
import { servicesData } from "./data/services";
import { CLUSTER } from "./data/session";
import { sloData } from "./data/slo";
import { telemetryData } from "./data/telemetry";
import { expectFits } from "./support/fits";
import { addProbe } from "./support/page-checks";
import { expect, test } from "./support/test";

test.describe("应用只送来一部分链路", () => {
  const SCALED = { percent: 10, scaled: true };
  const RECEIVED = { percent: 20, scaled: false };

  test.beforeEach(({ backend }) => {
    const list = servicesData["GET /api/v2/observe/services"];
    backend.on("GET /api/v2/observe/services", { ...list, items: list.items.map((s, i) => ({ ...s, sampling: i === 0 ? SCALED : i === 1 ? RECEIVED : null })) });
  });

  test("服务清单：乘回去的与只是收到的各说各的，全送的不多说", async ({ page, app, t }) => {
    const s = t.ui.services.sampling;
    await app.open(paths.services());
    const tags = page.locator("main .tag", { hasText: fill(s.tag, { pct: "" }).split("%")[0].trim() });
    await expect(tags).toHaveCount(2);
    await expect(page.getByTitle(fill(s.scaled, { pct: 10 }))).toBeVisible();
    await expect(page.getByTitle(fill(s.received, { pct: 20 }))).toBeVisible();
  });

  test("服务清单 400 宽放得下", async ({ page, app }) => {
    await addProbe(page);
    await page.setViewportSize({ width: 400, height: 860 });
    await app.open(paths.services());
    await expectFits(page);
  });

  test("链路页：请求数旁边写着送来百分之几", async ({ page, app, t, backend }) => {
    backend.on("GET /api/v2/observe/traces/overview", { ...telemetryData["GET /api/v2/observe/traces/overview"], sampling: SCALED });
    await app.open(paths.traces({ name: "checkout", namespace: "shop", env: undefined }));
    await expect(page.getByText(fill(t.ui.services.sampling.tag, { pct: 10 })).first()).toBeVisible();
  });
});

test.describe("从集群里面连不上自己的域名", () => {
  const HOST = "api.example.com";
  const view = sloData["GET /api/v2/probes"];
  const items = view.items.map((it) => (it.host === HOST ? { ...it, state: "inside_blocked" as const, tag: "inside_blocked" as const } : it));

  test("请人从外面试一次；打得开点一下就记下", async ({ page, app, t, backend }) => {
    const p = t.ui.slo.probes;
    let sent: unknown = null;
    backend.on("GET /api/v2/probes", { ...view, items });
    backend.on("PUT /api/v2/probes/outside/{host}", ({ params, body }) => {
      sent = { host: params.host, ...body };
      backend.on("GET /api/v2/probes", { ...view, items: items.map((it) => (it.host === HOST ? { ...it, tag: "confirmed_outside" as const } : it)) });
      return undefined;
    });
    await app.open(paths.slo());
    await expect(page.getByText(p.tags.inside_blocked).first()).toBeVisible();
    await page.getByRole("button", { name: fill(p.inside.confirm, { host: HOST }) }).click();
    await expect(page.getByText(p.tags.confirmed_outside).first()).toBeVisible();
    await expect(page.getByRole("button", { name: fill(p.inside.confirm, { host: HOST }) })).toHaveCount(0);
    expect(sent).toEqual({ host: HOST, clusterId: CLUSTER, reachable: true });
  });

  test.describe("没登录", () => {
    test.use({ viewer: "guest" });
    test("看得到是哪一个，没有能点的", async ({ page, app, t, backend }) => {
      backend.on("GET /api/v2/probes", { ...view, items });
      await app.open(paths.slo());
      await expect(page.getByText(t.ui.slo.probes.tags.inside_blocked).first()).toBeVisible();
      await expect(page.getByRole("button", { name: fill(t.ui.slo.probes.inside.confirm, { host: HOST }) })).toHaveCount(0);
    });
  });
});

test("k3s 不用 etcd：集群底层那一行叫集群数据库", async ({ page, app, t, backend }) => {
  const platform = infraData["GET /api/v2/observe/platform"];
  const rows = platform.data.rows.map((r) => (r.key === "etcd" ? { ...r, key: "datastore" as const, tone: "warn" as const, text: { code: "platform.datastore.slow" as const, params: { node: "node-1", ms: 1400 } } } : r));
  backend.on("GET /api/v2/observe/platform", { ...platform, data: { ...platform.data, tone: "warn", rows } });
  await app.open(paths.infra());
  await expect(page.getByText(t.ui.platform.rows.datastore, { exact: true })).toBeVisible();
  await expect(page.getByText(t.ui.platform.rows.etcd, { exact: true })).toHaveCount(0);
});
