/** 存下的规则读不出来：写明现在不用、怎么改，开关锁着（按下去会把空的存成「全部集群」）；读得出来的那几条照旧 */
import { MOCK_NOTIFY_RULES } from "@/mock/notify";
import { paths } from "@/lib/paths";
import { expect, test } from "./support/test";

test("读不出来的规则：说现在不用，开关按不动，还能编辑", async ({ page, app, backend, t }) => {
  const n = t.notifications;
  const [broken, ...rest] = MOCK_NOTIFY_RULES;
  const rules = [{ ...broken, clusterIds: [], unreadable: true }, ...rest];
  backend.on("GET /api/v2/notify/rules", { message: "ok", data: rules, total: rules.length });

  await app.open(paths.notify("rule"));
  const row = (name: string) => page.locator("main [role=row], main .tr, main tr").filter({ hasText: name }).first();
  await expect(row(broken.name)).toContainText(n.rules.unreadable);
  await expect(page.getByText(n.rules.unreadable)).toHaveCount(1);
  await expect(row(broken.name).getByRole("switch")).toHaveCount(0);
  await expect(row(broken.name).getByRole("img", { name: t.ui.common.enabled })).toBeVisible();
  await expect(row(rest[0].name).getByRole("switch")).toBeEnabled();
  await expect(row(broken.name).getByRole("button", { name: t.ui.common.edit })).toBeEnabled();
});
