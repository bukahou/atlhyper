/** 设置 · 通知的「现在」：什么事会通知、发到哪里。数据由主控的代码算出来（src/mock/notify/outline.json） */
import { MOCK_NOTIFY_OUTLINE } from "@/mock/notify";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import type { Schemas } from "./support/routes";
import { expect, test } from "./support/test";

type Outline = Schemas["NotifyOutline"];
const KEY = "GET /api/v2/notify/outline";
const given = (over: Partial<Outline>) => ({ message: "ok", data: { ...(MOCK_NOTIFY_OUTLINE as Outline), ...over } });

test("一进通知设置就看得到：一句话说通知谁，下面每一类事一行写发给谁、按哪条规则、谁有问题", async ({ page: p, app, t }) => {
  const s = t.ui.notify.outline;
  await app.open(paths.settings("notify"));
  await expect(p.getByRole("heading", { name: fill(s.say.partly, { names: "On-call channel、Ops mail" }) })).toBeVisible();
  const rows = p.getByRole("table", { name: s.title }).locator(".tr:not(.th)");
  await expect(rows).toHaveCount(3);
  await expect(rows.nth(0)).toContainText(s.topics.incident);
  await expect(rows.nth(0)).toContainText(s.problem.last_failed);
  await expect(rows.nth(0).getByRole("link", { name: fill(s.byRule, { name: "Production, high and above" }) })).toHaveAttribute("href", paths.notify("rule"));
  await expect(rows.nth(1)).toContainText("On-call channel");
  await expect(rows.nth(1)).not.toContainText("Ops mail");
  await expect(p.getByText("On-call channel", { exact: false }).last()).toContainText(t.notifications.deliveries.statusLabel.success);
});

test("关掉的那一类照样占一行，写明没启用", async ({ page: p, app, backend, t }) => {
  const s = t.ui.notify.outline;
  backend.on(KEY, given({ topics: [{ source: "incident", on: false, paths: [] }] }));
  await app.open(paths.notify());
  const rows = p.getByRole("table", { name: s.title }).locator(".tr:not(.th)");
  await expect(rows).toHaveCount(1);
  await expect(rows.nth(0)).toContainText(s.topics.incident);
  await expect(rows.nth(0)).toContainText(s.off);
});

test("一类事分几处去：每一处写明是哪几档严重度、哪些集群；谁也收不到的标出来", async ({ page: p, app, backend, t }) => {
  const s = t.ui.notify.outline;
  const to = (name: string, gets: boolean, problem: "" | "no_webhook") => ({ id: name.length, name, type: "slack" as const, gets, problem });
  const path = (over: Partial<Outline["topics"][number]["paths"][number]>) => ({ severities: ["critical" as const, "high" as const], clusterIds: ["prod"], otherClusters: false, rules: [], byPolicy: true, outcome: "sends" as const, receivers: [to("On-call", true, "")], ...over });
  backend.on(KEY, given({ topics: [{ source: "incident", on: true, paths: [path({}), path({ clusterIds: ["staging"], otherClusters: true, outcome: "cannot", receivers: [to("Dev", false, "no_webhook")] }), path({ severities: ["low"], outcome: "below_min", receivers: [] })] }] }));
  await app.open(paths.notify());
  const rows = p.getByRole("table", { name: s.title }).locator(".tr:not(.th)");
  const sev = t.notifications.severity;
  await expect(rows.nth(0)).toContainText(`${fill(s.severities, { list: `${sev.critical}、${sev.high}` })} · prod`);
  await expect(rows.nth(1)).toContainText(`staging、${s.otherClusters}`);
  await expect(rows.nth(1)).toContainText(s.problem.no_webhook);
  await expect(rows.nth(1).locator(".t-warn")).toHaveText(s.outcome.cannot);
  await expect(rows.nth(2)).toContainText(s.outcome.below_min);
});

for (const [state, tab] of [["none", "recv"], ["off", "policy"]] as const) {
  test(`${state === "none" ? "谁也收不到" : "事件的通知关着"}：直说，并给去改的地方；有静默在生效也说`, async ({ page: p, app, backend, t }) => {
    const s = t.ui.notify.outline;
    backend.on(KEY, given({ state, reaches: [], activeSilences: 2, activeWindows: 1, lastDelivery: null }));
    await app.open(paths.notify());
    await expect(p.getByRole("heading", { name: s.say[state] })).toBeVisible();
    await expect(p.getByText(fill(s.quiet, { list: `${fill(s.quietSilences, { n: 2 })}、${fill(s.quietWindows, { n: 1 })}` }))).toBeVisible();
    await expect(p.getByText(s.never)).toBeVisible();
    await p.getByRole("link", { name: s.fix[state] }).click();
    await expect(p).toHaveURL(new RegExp(`tab=${tab}$`));
  });
}

test("改了接收人再回来看：重新取一遍，不拿刚才那份", async ({ page: p, app, backend, t }) => {
  const s = t.ui.notify.outline;
  await app.open(paths.notify());
  await p.getByRole("tab", { name: t.ui.notify.tabs.policy }).click();
  await app.settled();
  backend.on(KEY, given({ state: "off", reaches: [] }));
  await p.getByRole("tab", { name: t.ui.notify.tabs.now, exact: true }).click();
  await expect(p.getByRole("heading", { name: s.say.off })).toBeVisible();
});

test("系统自带的检测：怎么判断平时一行，点一下看全、再点收回；开关不用找", async ({ page: p, app, t }) => {
  const b = t.ui.notify.cond.builtin;
  await app.open(paths.notify("cond"));
  const row = p.getByRole("table", { name: b.title }).locator(".tr", { hasText: b.names.sustained }).first();
  const text = row.locator(".long-text");
  const height = async () => (await row.boundingBox())!.height;
  expect(await height()).toBeLessThan(60);
  await text.click();
  await expect(text).toHaveAttribute("aria-expanded", "true");
  expect(await height()).toBeGreaterThan(100);
  await text.click();
  expect(await height()).toBeLessThan(60);
  await expect(row.getByRole("switch")).toBeVisible();
});
