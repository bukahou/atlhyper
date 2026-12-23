/** SLO 的版面：没达标的在最前，没有请求的收在最后一行 */
import { paths } from "@/ui/paths";
import { sloData } from "../data/slo";
import { expect, test } from "../support/test";

const probes = sloData["GET /api/v2/probes"];
const list = sloData["GET /api/v2/slo/domains/v2"];
const quiet = Array.from({ length: 7 }, (_, i) => ({ ...list.domains[2], domain: `idle-${i}.example.com`, status: "unknown" as const, targetSummary: null, summary: null, errorBudgetRemaining: null }));
const response = { ...list, domains: [...list.domains, ...quiet] };

test("没达标的是第一行；没有请求的收成一行，点开才列", async ({ page: p, app, backend, t }) => {
  backend.on("GET /api/v2/slo/domains/v2", response);
  await app.open(paths.slo());
  const rows = p.getByRole("table", { name: t.ui.slo.table.title }).locator(".tr-btn");
  await expect(rows).toHaveCount(3);
  await expect(rows.first()).toContainText(t.ui.slo.status.critical);
  await expect(p.getByText("idle-0.example.com")).toHaveCount(0);
  await p.getByRole("button", { name: /7 个/ }).click();
  await expect(rows).toHaveCount(10);
});

test("选中的入口正好没有请求：一直列着", async ({ page: p, app, backend }) => {
  backend.on("GET /api/v2/slo/domains/v2", response);
  await app.open(paths.slo("idle-3.example.com"));
  await expect(p.getByRole("button", { name: "idle-3.example.com" })).toBeVisible();
});

test("有回应但不知道好不好的入口：不标红、说清为什么，点它直接去填这个入口的检查地址", async ({ page: p, app, backend, t }) => {
  const [first, second] = probes.items;
  const target = { host: second.host, path: "/", expect: "2xx_3xx", intervalSeconds: 30, failAfter: 3, configured: false, updatedBy: "", updatedAt: "" } as const;
  backend.on("GET /api/v2/probes", {
    ...probes,
    items: [first, { ...second, state: "unverified", tag: "unverified", last: { ...second.last!, statusCode: 404 }, bars: second.bars.map((b) => ({ ...b, state: "unverified" as const })) }],
  });
  backend.on("GET /api/v2/probes/config", {
    items: [{ ...target, host: first.host }, target],
    options: { expects: ["2xx", "2xx_3xx"], intervalMin: 30, intervalMax: 3600, failAfterMin: 1, failAfterMax: 10 },
  });
  await app.open(paths.slo());
  const u = t.ui.slo.probes.unverified;
  await expect(p.getByText(u.note.replace("{n}", "1"))).toBeVisible();
  const row = p.getByRole("table", { name: t.ui.slo.probes.title }).locator(".tr-btn", { hasText: second.host });
  await expect(row).toContainText(t.ui.slo.probes.tags.unverified);
  await expect(row.locator(".bars i.crit")).toHaveCount(0);
  await p.getByRole("button", { name: u.entry.replace("{host}", second.host).replace("{path}", "/").replace("{code}", "404") }).click();
  await expect(p.getByRole("combobox", { name: t.ui.slo.probes.modal.host })).toHaveValue(second.host);
});

test("只开了 http 的入口：证书一栏写没有证书，不标红", async ({ page: p, app, backend, t }) => {
  const [first, second] = probes.items;
  backend.on("GET /api/v2/probes", { ...probes, items: [first, { ...second, state: "ok", tag: "reachable", cert: null, last: { ...second.last!, scheme: "http" } }] });
  await app.open(paths.slo());
  const row = p.getByRole("table", { name: t.ui.slo.probes.title }).locator(".tr-btn", { hasText: second.host });
  await expect(row).toContainText(t.ui.slo.probes.noCertHTTP);
  await expect(row).toContainText(t.ui.slo.probes.tags.reachable);
});

test("刚装好、数据还太少的入口：写数据还太少，不写没达标、预算用完", async ({ page: p, app, backend, t }) => {
  const slo = sloData["GET /api/v2/slo/domains/v2"];
  const [first] = slo.domains;
  backend.on("GET /api/v2/slo/domains/v2", {
    ...slo,
    domains: [{ ...first, status: "unknown", errorBudgetRemaining: null, budget: undefined, partialData: { spanSeconds: 600, enough: false } }],
    summary: { ...slo.summary, total: 1, judged: 0, passing: 0, tooEarly: 1, dataSpanSeconds: 600, tightestBudget: null, slowest: null, avgAvailability: null, avgErrorBudget: null },
  });
  await app.open(paths.slo());
  const row = p.locator(".tr-btn", { hasText: first.domain }).first();
  await expect(row).toContainText(t.ui.slo.tooEarly);
  await expect(p.getByText(t.ui.slo.budgetExhausted)).toHaveCount(0);
  await expect(p.getByText(t.ui.slo.stats.passingNoteEarly.replace("{n}", "1"))).toBeVisible();
});
