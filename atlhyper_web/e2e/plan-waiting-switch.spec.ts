/** 「方案等你处理」的开关：默认开着，关掉后记得住 */
import { MOCK_DETECTORS } from "@/mock/notify/detectors";
import { paths } from "@/lib/paths";
import { expect, test } from "./support/test";

test("默认开着；关掉后发出去的是关，刷新后仍是关着的，再打开也行", async ({ page, app, backend, t }) => {
  let enabled = true;
  const now = () => MOCK_DETECTORS.detectors.map((d) => (d.key === "plan_waiting" ? { ...d, enabled } : d));
  backend.on("GET /api/v2/notify/detectors", () => ({ detectors: now() }));
  backend.on("PUT /api/v2/notify/detectors/{key}", ({ body }) => {
    enabled = body.enabled;
    return now().find((d) => d.key === "plan_waiting")!;
  });
  await app.open(paths.notify("cond"));

  const b = t.ui.notify.cond.builtin;
  const row = page.getByRole("row").filter({ hasText: b.names.plan_waiting });
  await expect(row).toContainText(b.how.plan_waiting);
  await expect(row).toContainText(b.opens.alert);
  const toggle = row.getByRole("switch");
  await expect(toggle).toHaveAttribute("aria-checked", "true");

  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-checked", "false");
  await app.settled();
  const [call] = backend.callsTo("PUT /api/v2/notify/detectors/{key}");
  expect(call.params.key).toBe("plan_waiting");
  expect(call.body).toEqual({ enabled: false });

  await app.open(paths.notify("cond"));
  await expect(toggle).toHaveAttribute("aria-checked", "false");
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-checked", "true");
});
