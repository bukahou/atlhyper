/** 「内存快到上限」的事件：曲线、上限线、估的时刻；几个 Pod 一起涨的写明；没有这条证据的事件没有这张卡 */
import { ACTIVE_INCIDENT, incidentDetail } from "./data/incidents";
import { ago, HOUR, MINUTE } from "./data/time";
import { expect, test } from "./support/test";
import { paths } from "@/lib/paths";

const MIB = 1024 * 1024;
const detail = "GET /api/v2/aiops/incidents/{id}";
const filling = {
  signal: "memory_filling" as const, reason: "", affectedMembers: 1, detail: "", firstSeen: ago(20 * MINUTE), lastSeen: ago(MINUTE), hits: 20, maxScore: 0.55, usual: null,
  memory: {
    pod: "checkout-7d9f-abcde", container: "checkout", pods: 2, limitBytes: 512 * MIB, nowBytes: 440 * MIB, perHourBytes: 40 * MIB,
    since: ago(8 * HOUR), fullFrom: ago(-1 * HOUR), fullTo: ago(-3 * HOUR),
    curve: { from: ago(9 * HOUR), stepSeconds: 600, bytes: Array.from({ length: 54 }, (_, i) => (i === 20 ? 0 : Math.round((90 + 6.5 * i) * MIB))) },
  },
};

test("曲线、上限与估的时刻；手机上不横向溢出", async ({ page, app, backend, t }) => {
  const c = t.aiops.detail.memoryFilling;
  backend.on(detail, { ...incidentDetail, evidence: [filling] });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const card = page.locator("section.card", { has: page.getByText(c.title, { exact: true }) }).filter({ has: page.getByRole("img", { name: c.title }) });
  await expect(card.getByRole("img", { name: c.title }).locator("path.ln")).toBeVisible();
  await expect(card.getByText("512", { exact: false }).first()).toBeVisible();
  await expect(card.getByText("40", { exact: false }).first()).toBeVisible();
  await expect(card.locator("svg title").filter({ hasText: c.earliest })).toHaveCount(1); // 竖线的字悬停才看得到，时刻写在曲线下面
  if (process.env.SHOTS) await card.screenshot({ path: `${process.env.SHOTS}/memory-wide.png` });
  await page.setViewportSize({ width: 390, height: 840 });
  expect(await card.evaluate((el) => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
  if (process.env.SHOTS) await card.screenshot({ path: `${process.env.SHOTS}/memory-narrow.png` });
});

test("别的事件没有这张卡", async ({ page, app, t }) => {
  await app.open(paths.incident(ACTIVE_INCIDENT));
  await expect(page.getByRole("img", { name: t.aiops.detail.memoryFilling.title })).toHaveCount(0);
});
