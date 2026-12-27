/** 依赖图：一块的边框与圆点是同一个颜色 */
import { paths } from "@/ui/paths";
import { servicesData } from "./data/services";
import { expect, test } from "./support/test";

test("每一块的边框与圆点颜色一致，出事的源头两处都是红的", async ({ page, app, backend }) => {
  const view = servicesData["GET /api/v2/observe/services/map"];
  backend.on("GET /api/v2/observe/services/map", { ...view, nodes: view.nodes.map((n, i) => (i === 1 ? { ...n, incidentId: "inc-1", status: { ...n.status, tone: "warn" as const } } : n)) });
  await app.open(paths.serviceMap());
  await expect(page.locator("svg .mn").first()).toBeVisible();
  const tones = await page.locator("svg g:has(> .mn)").evaluateAll((all) => all.map((g) => ["mn", "md"].map((c) => ["warn", "crit"].find((x) => g.querySelector(`.${c}`)?.classList.contains(x)) ?? "")));
  for (const [border, dot] of tones) expect(border).toBe(dot);
  expect(tones.some(([border]) => border === "crit")).toBe(true);
});
