/** 事件：计划内的单独看得见；调查报告的序号与标题在同一行 */
import { ACTIVE_INCIDENT, activeIncident, plannedIncident } from "./data/incidents";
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

test("调查报告里「代码修改建议」「下一步」的序号和标题在同一行", async ({ page, app }) => {
  await app.open(paths.incident(ACTIVE_INCIDENT));
  for (const title of ["Limit the order history query", "Set a query timeout shorter than the request timeout", "Raise the memory limit of orders-db"]) {
    const item = page.getByRole("listitem").filter({ hasText: title }).last();
    const [row, text] = [(await item.boundingBox())!, (await item.getByText(title, { exact: true }).boundingBox())!];
    expect(text.y - row.y, `「${title}」前面的序号没有单独占一行`).toBeLessThan(text.height / 2);
  }
});
