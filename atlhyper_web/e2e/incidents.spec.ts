/** 事件：计划内的单独看得见；详情页第一屏就有原因与怎么办，序号与标题在同一行 */
import { ACTIVE_INCIDENT, activeIncident, investigation, plannedDetail, plannedIncident, rolledBackPlan } from "./data/incidents";
import { expect, test } from "./support/test";
import { paths } from "@/ui/paths";

test("计划内的事件不混在故障里，点「计划内」看得到、写明因为什么", async ({ page, app, t }) => {
  await app.open(paths.incidents());
  const { tag, list } = t.ui.expected;
  const faults = page.getByRole("table", { name: t.ui.incidents.table.title });
  await expect(faults.getByRole("link", { name: activeIncident.subjectName }).first()).toBeVisible();
  await expect(faults.locator(`a[href="${paths.incident(plannedIncident.id)}"]`)).toHaveCount(0);

  await page.getByRole("button", { name: `${tag} 1` }).click();
  await app.settled();
  const planned = page.getByRole("table", { name: list.title });
  await expect(planned.locator(`a[href="${paths.incident(plannedIncident.id)}"]`).first()).toBeVisible();
  await expect(planned.getByText(plannedIncident.expected!.label)).toBeVisible();
});

test("「接下来做什么」的序号和标题在同一行", async ({ page, app }) => {
  await app.open(paths.incident(ACTIVE_INCIDENT));
  for (const title of ["Roll back checkout to 3.5.5", "Raise the memory limit of orders-db"]) {
    const item = page.getByRole("listitem").filter({ hasText: title }).last();
    const [row, text] = [(await item.boundingBox())!, (await item.getByText(title, { exact: true }).boundingBox())!];
    expect(text.y - row.y, `「${title}」前面的序号没有单独占一行`).toBeLessThan(text.height / 2);
  }
});

test("事件详情：不用滚动就看得到原因与建议的写法", async ({ page, app }) => {
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const fold = page.viewportSize()!.height;
  for (const text of [investigation.findings.rootCause.statement, "Limit the order history query"]) {
    const box = (await page.getByText(text).first().boundingBox())!;
    expect(box.y + box.height, `「${text}」在第一屏`).toBeLessThan(fold);
  }
  await expect(page.getByText("LIMIT 50", { exact: false }).first()).toBeVisible();
});

test("事件详情：计划内的先说不是故障、为什么断，不摆调查结论", async ({ page, app, t }) => {
  await app.open(paths.incident(plannedIncident.id));
  await expect(page.getByText(t.ui.expected.tag, { exact: true }).first()).toBeVisible();
  await expect(page.getByText(plannedDetail.expectedRelease!.to, { exact: false }).first()).toBeVisible();
  await expect(page.getByText(investigation.findings.rootCause.statement)).toHaveCount(0);
});

test("事件详情：改动没达标时写清是哪个服务、读到多少；改回后还没恢复也看得见", async ({ page, app, t }) => {
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const plan = page.locator(".plan").filter({ hasText: rolledBackPlan.title });
  const s = t.ui.incidents.plans;
  await expect(plan.getByText(s.status.rolled_back)).toBeVisible();
  const unmet = (v: string) => s.unmet.notMet["service.p99_ms"].replace("{service}", "payment").replace("{v}", v).replace("{limit}", "300");
  await expect(plan.getByText(unmet("1240"))).toBeVisible();
  await expect(plan.getByText(s.afterRollback.not_recovered)).toBeVisible();
  await expect(plan.getByText(unmet("980"))).toBeVisible();
  await expect(plan).not.toContainText(s.codes.changed_elsewhere);
});

test("改回后还没恢复的那一句用警示色，和旁边的说明分得开", async ({ page, app, t }) => {
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const plan = page.locator(".plan").filter({ hasText: rolledBackPlan.title });
  const s = t.ui.incidents.plans;
  const color = (text: string) => plan.getByText(text).first().evaluate((el) => getComputedStyle(el).color);
  expect(await color(s.afterRollback.not_recovered)).not.toBe(await color(s.confirmedBy.receipt));
});
