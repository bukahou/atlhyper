/** SLO 的版面：没达标的在最前，没有请求的收在最后一行 */
import { paths } from "@/ui/paths";
import { sloData } from "../data/slo";
import { expect, test } from "../support/test";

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
