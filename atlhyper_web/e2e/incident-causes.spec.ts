/** 事件详情第一屏的「为什么」：一句大字、再往前、依据逐条，各种查到哪一步都写得清楚；以前的报告整段显示 */
import { LANGUAGES } from "@/i18n/language-preference";
import type { Page } from "@playwright/test";
import { ACTIVE_INCIDENT, halfInvestigation, incidentDetail, investigation, oldInvestigation, unclearInvestigation } from "./data/incidents";
import { insightsData } from "./data/insights";
import type { Schemas } from "./support/routes";
import { expect, test } from "./support/test";
import { fill } from "@/ui/format/template";
import { paths } from "@/ui/paths";

const INVESTIGATION = "GET /api/v2/aiops/incidents/{id}/investigation";
const incident = paths.incident(ACTIVE_INCIDENT);
const causesOf = (inv: Schemas["IncidentInvestigation"]) => inv.findings.causes!;
const why = (page: Page) => page.locator(".g-why");
const pct = (text: string, v: number) => text.replace("{pct}", String(Math.round(v * 100)));

test("查清了：直接原因是大字，根本原因写再往前；原因只说一遍，不写百分数；总结收在「怎么查的」里", async ({ page, app, t }) => {
  await app.open(incident);
  const w = t.ui.glance.why;
  const card = why(page);
  const { direct, root } = causesOf(investigation);
  await expect(card.locator(".g-cause")).toHaveText(direct.statement);
  await expect(card.getByText(fill(w.further, { s: root.statement }))).toBeVisible();
  await expect(card.locator(".card-hd")).toContainText(w.clear.found);
  await expect(card.getByText(pct(t.ui.incidents.investigation.confidence, direct.confidence))).toHaveCount(0);
  for (const text of [direct.statement, root.statement]) await expect(page.getByText(text, { exact: false }), "同一句只说一次").toHaveCount(1);
  const summary = page.getByText(investigation.findings.summary);
  await expect(summary).toBeHidden();
  await page.locator("summary").filter({ hasText: t.ui.glance.folds.process }).click();
  await expect(summary).toBeVisible();
});

test("依据逐条列在原因下面，还不确定的打问号；说的是哪一处的点得过去看那一处", async ({ page, app, backend, t }) => {
  const [first, ...rest] = investigation.findings.confirmed;
  backend.on(INVESTIGATION, { ...investigation, findings: { ...investigation.findings, confirmed: [{ ...first, entityKey: "shop/service/checkout" }, ...rest] } });
  await app.open(incident);
  const card = why(page);
  for (const p of investigation.findings.confirmed) await expect(card.getByText(p.statement)).toBeVisible();
  await expect(card.locator("li", { hasText: investigation.findings.open[0].statement }).locator(".ic.q")).toBeVisible();
  await card.getByRole("button", { name: t.ui.glance.why.see }).click();
  await expect(page.locator(".g-lane.on")).toContainText("checkout");
  await expect(page.locator(".evidence")).toBeVisible();
});

test("只查清了直接原因：写多半是这样，根本原因写可能，还差什么打问号；可以补充说明再查一次", async ({ page, app, backend, t }) => {
  backend.on(INVESTIGATION, halfInvestigation);
  await app.open(incident);
  const w = t.ui.glance.why;
  const { direct, root, gap } = causesOf(halfInvestigation);
  const card = why(page);
  await expect(card.locator(".card-hd")).toContainText(w.clear.partial);
  await expect(card.locator(".g-cause")).toHaveText(direct.statement);
  await expect(card.getByText(fill(w.furtherLikely, { s: root.statement }))).toBeVisible();
  await expect(card.locator("li", { hasText: gap }).locator(".ic.q")).toBeVisible();
  await expect(page.getByText(t.ui.incidentPage.main.rerunLead), "有了新线索可以再查一次").toBeVisible();
});

test("一样都没查清：写最可能的，说不出根本原因就不写；还差什么只说一次", async ({ page, app, backend, t }) => {
  backend.on(INVESTIGATION, unclearInvestigation);
  await app.open(incident);
  const w = t.ui.glance.why;
  const { direct, gap } = causesOf(unclearInvestigation);
  const card = why(page);
  await expect(card.locator(".card-hd")).toContainText(w.clear.unclear);
  await expect(card.locator(".g-cause")).toHaveText(fill(w.likely, { s: direct.statement }));
  await expect(card.locator(".g-further")).toHaveCount(0);
  await expect(card.getByText(gap)).toHaveCount(1);
});

test("以前的报告：原因照旧是一整段，不拆成两样；更早的文字报告写明没有依据", async ({ page, app, backend, t }) => {
  const w = t.ui.glance.why;
  const lead = why(page).locator(".g-cause");
  const { statement } = oldInvestigation.findings.rootCause;
  backend.on(INVESTIGATION, oldInvestigation);
  await app.open(incident);
  await expect(lead).toHaveText(statement);
  await expect(why(page).locator(".g-further")).toHaveCount(0);

  backend.on(INVESTIGATION, { ...oldInvestigation, conclusion: "unclear", findings: { ...oldInvestigation.findings, confidence: 0.4 } });
  await page.reload();
  await app.settled();
  await expect(lead).toHaveText(fill(w.likely, { s: statement }));

  backend.on(INVESTIGATION, { ...oldInvestigation, structured: false, findings: { ...oldInvestigation.findings, summary: "", confidence: 0, confirmed: [], open: [] } });
  await page.reload();
  await app.settled();
  await expect(why(page).locator(".card-hd")).toContainText(w.clear.legacy);
  await expect(lead).toHaveText(statement);
});

test("以前的调查：分两栏的写明是哪一样、把握说的就是那一句；更早的照旧整段", async ({ page, app, t }) => {
  await app.open(incident);
  const list = page.locator("details.inv-steps").filter({ hasText: t.ui.incidents.investigation.history.split("{n}")[0] });
  await page.locator("details", { has: list }).last().locator("summary").first().click();
  await list.locator("summary").click();
  const [half, old] = investigation.history;
  const item = (text: string) => list.getByRole("listitem").filter({ hasText: text });
  await expect(item(t.ui.incidentPage.cause.lead.direct.replace("{s}", half.lead!.statement))).toContainText(pct(t.ui.incidents.investigation.confidence, half.lead!.confidence));
  await expect(item(old.rootCause)).toContainText(pct(t.ui.incidents.investigation.confidence, old.confidence));
  await expect(page.getByText(half.rootCause)).toHaveCount(0);
});

test("总览：调查那一句写明是根本原因还是直接原因", async ({ page, app, backend, t }) => {
  const brief = insightsData["GET /api/v2/overview/brief"];
  const lead = halfInvestigation.findings.causes!.direct.statement;
  backend.on("GET /api/v2/overview/brief", { ...brief, body: [{ code: "brief.incident_direct_cause", params: { statement: lead } }] });
  await app.open("/");
  await expect(page.getByText(t.ui.insight.codes["brief.incident_direct_cause"].replace("{statement}", lead))).toBeVisible();
});

test.describe("没有读结论的权限", () => {
  test.use({ viewer: "guest" });

  test("只说查清了直接原因、根本原因还不确定，看不到内容，也不去取", async ({ page, app, backend, t }) => {
    backend.on("GET /api/v2/aiops/incidents/{id}", { ...incidentDetail, investigationState: "partial" });
    backend.on(INVESTIGATION, halfInvestigation);
    await app.open(incident);
    await expect(page.getByRole("heading", { name: t.ui.incidentPage.locked.title.partial })).toBeVisible();
    const { direct, root, gap } = causesOf(halfInvestigation);
    for (const text of [direct.statement, root.statement, gap]) await expect(page.getByText(text)).toHaveCount(0);
    expect(backend.callsTo(INVESTIGATION)).toHaveLength(0);
  });
});

for (const language of LANGUAGES) {
  test.describe(`手机（${language}）`, () => {
    test.use({ viewport: { width: 400, height: 860 }, language });

    test("原因、依据、怎么办上下排，不左右滚", async ({ page, app, backend }) => {
      backend.on(INVESTIGATION, halfInvestigation);
      await app.open(incident);
      const [cause, todo] = [(await why(page).boundingBox())!, (await page.locator(".g-todo-card").boundingBox())!];
      expect(cause.y + cause.height).toBeLessThanOrEqual(todo.y);
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), "整页不左右滚").toBeLessThanOrEqual(0);
    });
  });
}
