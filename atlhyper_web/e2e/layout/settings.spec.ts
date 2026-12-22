/** 设置的版面 */
import { paths } from "@/ui/paths";
import { settingsData } from "../data/settings";
import { expect, test } from "../support/test";

test("入口路径的域名一个一格、排成列，不连成一段", async ({ page: p, app, backend }) => {
  const KEY = "GET /api/v2/admin/clusters/{clusterId}/entry-path";
  const base = settingsData[KEY]({ params: { clusterId: "demo" }, query: new URLSearchParams(), body: undefined }).data;
  const hosts = Array.from({ length: 17 }, (_, i) => `site-${i}.example.com`);
  backend.on(KEY, { message: "ok", data: { ...base, derived: { ...base.derived, gateways: base.derived.gateways.slice(0, 1).map((g) => ({ ...g, hosts })) } } });
  await app.open(paths.settings("clusters"));
  const items = p.locator(".hosts li").filter({ hasText: "site-" });
  await expect(items).toHaveCount(17);
  const lefts = new Set(await items.evaluateAll((els) => els.map((el) => el.getBoundingClientRect().left)));
  expect(lefts.size).toBeGreaterThan(1);
});
