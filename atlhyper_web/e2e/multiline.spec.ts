/** 多行的输入框写几行就有几行高：只有一行高时，写到第二行就看不到前面写了什么 */
import { ACTIVE_INCIDENT } from "./data/incidents";
import { paths } from "@/lib/paths";
import { expect, test } from "./support/test";

test("重新调查的补充说明、加成员：按几行画就看得到几行", async ({ page, app, t }) => {
  const tall = () =>
    page.locator("textarea").evaluate((box: HTMLTextAreaElement) => {
      const style = getComputedStyle(box);
      return { rows: box.rows, fits: box.clientHeight - parseFloat(style.paddingTop) - parseFloat(style.paddingBottom) >= box.rows * parseFloat(style.lineHeight) - 1 };
    });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  await page.locator("summary").filter({ hasText: t.ui.glance.folds.process }).first().click();
  await page.getByRole("button", { name: t.ui.incidents.investigation.reinvestigate }).first().click();
  expect(await tall()).toEqual({ rows: 4, fits: true });
  await app.open(paths.settings("members"));
  await page.getByRole("button", { name: t.ui.members.addMembers }).click();
  expect(await tall()).toEqual({ rows: 4, fits: true });
});
