/** 事件详情第一屏的原因：直接原因与根本原因两行，各种查到哪一步都写得清楚；以前的报告整段显示 */
import { LANGUAGES } from "@/i18n/language-preference";
import type { Locator, Page } from "@playwright/test";
import { ACTIVE_INCIDENT, halfInvestigation, incidentDetail, investigation, oldInvestigation, unclearInvestigation } from "./data/incidents";
import { insightsData } from "./data/insights";
import type { Schemas } from "./support/routes";
import { expect, test } from "./support/test";
import { paths } from "@/ui/paths";

const INVESTIGATION = "GET /api/v2/aiops/incidents/{id}/investigation";
const incident = paths.incident(ACTIVE_INCIDENT);
const causesOf = (inv: Schemas["IncidentInvestigation"]) => inv.findings.causes!;
const card = (page: Page) => page.locator(".if-cause");
/** 标签右边（窄屏下面）的那一格 */
const beside = (scope: Locator, label: string) => scope.locator("dt", { hasText: new RegExp(`^${label}$`) }).locator("+ dd");
const pct = (text: string, v: number) => text.replace("{pct}", String(Math.round(v * 100)));

test("查清了：直接原因、根本原因各一行，标签在左、句子在右，各写各的把握；不再出现整段的原因", async ({ page, app, t }) => {
  await app.open(incident);
  const { main, cause } = t.ui.incidentPage;
  const main_ = card(page);
  const { direct, root } = causesOf(investigation);
  await expect(main_.getByText(main.found, { exact: true })).toBeVisible();
  for (const [label, x] of [[cause.direct, direct], [cause.root, root]] as const) {
    const row = beside(main_, label);
    await expect(row).toContainText(x.statement);
    await expect(row).toContainText(pct(t.ui.incidents.investigation.confidence, x.confidence));
    const [dt, dd] = [(await main_.getByText(label, { exact: true }).boundingBox())!, (await row.boundingBox())!];
    expect(dt.x + dt.width, `「${label}」在句子左边`).toBeLessThanOrEqual(dd.x);
    expect(Math.abs(dt.y - dd.y), `「${label}」与句子同一行`).toBeLessThan(8);
  }
  await expect(main_.getByText(cause.unclear)).toHaveCount(0);
  await expect(main_.getByText(cause.gap, { exact: true })).toHaveCount(0);
  await expect(page.getByText(investigation.findings.rootCause.statement)).toHaveCount(0);
  await expect(page.getByText(root.statement), "同一句只说一次").toHaveCount(1);
  // 事件总结挪到「查到了什么」里
  await expect(page.locator(".card", { has: page.getByRole("heading", { name: t.ui.incidentPage.found.title }) }).getByText(investigation.findings.summary)).toBeVisible();
});

test("只查清了直接原因：根本原因写还不确定、最可能是什么、还差什么，不拿直接原因顶上", async ({ page, app, backend, t }) => {
  backend.on(INVESTIGATION, halfInvestigation);
  await app.open(incident);
  const { main, cause } = t.ui.incidentPage;
  const { direct, root, gap } = causesOf(halfInvestigation);
  const main_ = card(page);
  await expect(main_.getByText(main.partial, { exact: true })).toBeVisible();
  await expect(beside(main_, cause.direct)).toContainText(direct.statement);
  await expect(beside(main_, cause.direct)).not.toContainText(cause.unclear);
  const row = beside(main_, cause.root);
  await expect(row).toContainText(cause.unclear);
  await expect(row).toContainText(cause.likely.replace("{s}", root.statement));
  await expect(row).toContainText(pct(t.ui.incidents.investigation.confidence, root.confidence));
  await expect(row).not.toContainText(direct.statement);
  await expect(beside(main_, cause.gap)).toHaveText(gap);
  await expect(page.getByText(main.rerunLead), "有了新线索可以再查一次").toBeVisible();
});

test("一样都没查清：两行都写还不确定，说不出最可能的就不写；还差什么只说一次", async ({ page, app, backend, t }) => {
  backend.on(INVESTIGATION, unclearInvestigation);
  await app.open(incident);
  const { main, cause } = t.ui.incidentPage;
  const { direct, gap } = causesOf(unclearInvestigation);
  const main_ = card(page);
  await expect(main_.getByText(main.unclear, { exact: true })).toBeVisible();
  await expect(main_.getByText(cause.unclear, { exact: true })).toHaveCount(2);
  await expect(beside(main_, cause.direct)).toContainText(cause.likely.replace("{s}", direct.statement));
  await expect(beside(main_, cause.root)).not.toContainText(cause.likely.split("{s}")[0]);
  await expect(main_.getByText(gap)).toHaveCount(1);
});

test("以前的报告：原因照旧是一整段与一个把握，不拆成两行", async ({ page, app, backend, t }) => {
  backend.on(INVESTIGATION, oldInvestigation);
  await app.open(incident);
  const { main, cause } = t.ui.incidentPage;
  const main_ = card(page);
  await expect(main_.getByText(main.found, { exact: true })).toBeVisible();
  await expect(beside(main_, main.cause)).toHaveText(oldInvestigation.findings.rootCause.statement);
  await expect(main_.getByText(cause.root, { exact: true })).toHaveCount(0);
  await expect(main_.getByText(pct(t.ui.incidents.investigation.confidence, oldInvestigation.findings.confidence))).toHaveCount(1);
  await expect(main_.getByText(oldInvestigation.findings.summary), "总结照旧在主卡里").toBeVisible();

  // 没查清的旧报告：写最可能与缺什么
  backend.on(INVESTIGATION, { ...oldInvestigation, conclusion: "unclear", findings: { ...oldInvestigation.findings, confidence: 0.4 } });
  await page.reload();
  await app.settled();
  await expect(beside(main_, main.likely)).toHaveText(oldInvestigation.findings.rootCause.statement);
  await expect(beside(main_, main.missing)).toHaveText(oldInvestigation.findings.open[0].statement);

  // 更早的文字报告
  backend.on(INVESTIGATION, { ...oldInvestigation, structured: false, findings: { ...oldInvestigation.findings, summary: "", confidence: 0, open: [] } });
  await page.reload();
  await app.settled();
  await expect(main_.getByText(main.legacy, { exact: true })).toBeVisible();
  await expect(beside(main_, main.cause)).toHaveText(oldInvestigation.findings.rootCause.statement);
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

    test("标签叠在句子上面，不左右滚", async ({ page, app, backend, t }) => {
      backend.on(INVESTIGATION, halfInvestigation);
      await app.open(incident);
      const { cause } = t.ui.incidentPage;
      const main_ = card(page);
      for (const label of [cause.direct, cause.root, cause.gap]) {
        const [dt, dd] = [(await main_.getByText(label, { exact: true }).boundingBox())!, (await beside(main_, label).boundingBox())!];
        expect(dt.y + dt.height, `「${label}」在句子上面`).toBeLessThanOrEqual(dd.y + 1);
        expect(dd.x + dd.width).toBeLessThanOrEqual(400);
      }
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), "整页不左右滚").toBeLessThanOrEqual(0);
    });
  });
}
