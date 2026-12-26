/** 每次发布之后有没有变差：服务清单、总览、变更三处写的是同一份 */
import { releaseWorseText } from "@/ui/release/after-text";
import { paths } from "@/ui/paths";
import { cartRelease, services, servicesData } from "./data/services";
import { NOW } from "./data/time";
import { OtherVersion } from "./support/routes";
import { expect, test } from "./support/test";

test("服务清单：变差了、还没好的写出什么时候发布、从多少到多少；别的行不写；手机上不用横着滚就看得全", async ({ page: p, app, t }) => {
  await app.open(paths.services());
  const s = t.ui.services;
  const row = p.locator("a.tr", { hasText: "cart" });
  const text = releaseWorseText(cartRelease, t.ui.releaseAfter, s.units, t.ui.join, new Date(NOW));
  expect(text).toContain("P95 52 毫秒 → 193 毫秒");
  await expect(row.locator(".tr-note")).toHaveText(text);
  await expect(row).toContainText(s.status.release_worse);
  await expect(p.locator(".tr-note")).toHaveCount(1);
  await p.setViewportSize({ width: 390, height: 900 });
  await app.settled();
  const box = (await row.locator(".tr-note").boundingBox())!;
  expect(box.x + box.width).toBeLessThanOrEqual(390);
});

test("换版那一会儿主控还是旧的：清单上没有这一项，照旧显示", async ({ page: p, app, backend, t }) => {
  backend.on("GET /api/v2/observe/services", () => new OtherVersion({ ...servicesData["GET /api/v2/observe/services"], items: services.map(({ release: _release, ...rest }) => rest) }));
  await app.open(paths.services());
  await expect(p.locator(".tr-note")).toHaveCount(0);
  await expect(p.getByText(t.ui.services.tableTitle)).toBeVisible();
});
