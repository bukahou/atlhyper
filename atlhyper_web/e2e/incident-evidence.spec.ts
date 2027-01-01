/** 事件详情的证据：比平时差的写出主要是哪个接口；说不出是哪个的不写这一句；容器只是没就绪的不写成容器异常 */
import { ACTIVE_INCIDENT, incidentDetail } from "./data/incidents";
import { ago, MINUTE } from "./data/time";
import { expect, test } from "./support/test";
import { paths } from "@/lib/paths";

const detail = "GET /api/v2/aiops/incidents/{id}";
const base = { affectedMembers: 1, detail: "", firstSeen: ago(40 * MINUTE), lastSeen: ago(MINUTE), hits: 40, maxScore: 0.8, memory: null };
const usual = { unit: "percent" as const, now: 12, sameTime: 0.3, days: 7, earlier: 0.2, since: ago(25 * MINUTE) };
const operation = { name: "POST /orders", sharePercent: 30, now: 40, usual: 0.2 };

test("主要是哪个接口比自己平时差；手机上不横向溢出", async ({ page, app, backend, t }) => {
  const d = t.aiops.detail;
  backend.on(detail, { ...incidentDetail, evidence: [{ ...base, signal: "apm_errors", reason: "above_usual", usual: { ...usual, operation } }, { ...base, signal: "container_crash", reason: "NotReady", usual: null }] });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const card = page.locator("details", { has: page.locator("summary", { hasText: d.evidenceTitle }) });
  await card.locator("summary").click();
  await expect(card.getByText("POST /orders", { exact: false })).toContainText("40%");
  await expect(card.getByText("POST /orders", { exact: false })).toContainText("0.2%");
  await expect(card.locator("b", { hasText: d.signalName.not_ready })).toBeVisible();
  await expect(card.locator("b", { hasText: d.signalName.container_crash })).toHaveCount(0);
  await page.setViewportSize({ width: 390, height: 840 });
  expect(await card.evaluate((el) => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
});

test("说不出是哪个接口的，不写这一句", async ({ page, app, backend, t }) => {
  backend.on(detail, { ...incidentDetail, evidence: [{ ...base, signal: "apm_errors", reason: "above_usual", usual }] });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  await page.locator("summary", { hasText: t.aiops.detail.evidenceTitle }).click();
  await expect(page.locator("b", { hasText: t.aiops.detail.signalName.apm_errors }).first()).toBeVisible();
  await expect(page.locator(".inc").getByText(t.aiops.detail.worse.operation.split("{name}")[0].trim(), { exact: false })).toHaveCount(0);
});
