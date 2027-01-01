/** 事件详情的版面：要人批准的在第一屏；没有要做的不占地方；同一件事不说两遍；颜色只说是谁、好不好 */
import type { Page } from "@playwright/test";
import { paths } from "@/lib/paths";
import { chain, incidentDetail, rollbackPlan } from "../data/incidents";
import { incidentKinds } from "../data/incident-kinds";
import type { FakeBackend } from "../support/backend";
import type { Handler, RouteKey } from "../support/routes";
import { expect, test } from "../support/test";
import { expectOnFirstScreen } from "./support";

const page = paths.incident("inc-1001");
const use = (backend: FakeBackend, kind: keyof typeof incidentKinds) => {
  for (const [key, handler] of Object.entries(incidentKinds[kind])) backend.on(key as RouteKey, handler as Handler<RouteKey>);
};
const box = async (p: Page, selector: string) => (await p.locator(selector).boundingBox())!;

for (const [width, height] of [[1440, 900], [1280, 720], [2560, 1300], [390, 844]]) {
  test(`${width} 宽：等批准的方案与批准的按钮在第一屏，没有收着`, async ({ page: p, app, t }) => {
    await p.setViewportSize({ width, height });
    await app.open(page);
    const plan = p.locator("#incident-plans .plan").first();
    await expectOnFirstScreen(p, plan.getByRole("button", { name: t.ui.incidents.plans.approve }));
    await expectOnFirstScreen(p, plan.getByText("Roll back checkout to 3.5.5", { exact: true }));
  });
}

test("手机上：等批准的方案、为什么、别的建议、怎么传开的，依次往下", async ({ page: p, app }) => {
  await p.setViewportSize({ width: 390, height: 844 });
  await app.open(page);
  const at = async (selector: string) => (await box(p, selector)).y;
  const ys = [await at("#incident-plans"), await at("#incident-investigation"), await at(".g-todo-card"), await at("#incident-spread")];
  expect(ys).toEqual([...ys].sort((a, b) => a - b));
});

for (const language of ["zh", "ja", "en"] as const) {
  test.describe(language, () => {
    test.use({ language });
    test("手机上字宽半个像素时，方案里每一样都在那一块里面，字没有被截", async ({ page: p, app }) => {
      await p.setViewportSize({ width: 390, height: 844 });
      await app.open(page);
      const plan = p.locator("#incident-plans .plan").first();
      const outside = await plan.evaluate((el) => {
        el.style.letterSpacing = "0.5px";
        const edge = el.getBoundingClientRect().right - parseFloat(getComputedStyle(el).paddingRight);
        return [...el.querySelectorAll<HTMLElement>("*")].filter((e) => e.getBoundingClientRect().right > edge + 1 || e.scrollWidth > e.clientWidth + 1 && e.clientWidth > 0).map((e) => `${e.tagName} ${e.innerText.slice(0, 40)}`);
      });
      expect(outside).toEqual([]);
    });
  });
}

test("批准的按钮在依据前面，弹窗里照样逐条写会动什么、怎么算达标、没达标怎样", async ({ page: p, app, t }) => {
  const s = t.ui.incidents.plans;
  await app.open(page);
  const plan = p.locator("#incident-plans .plan").first();
  const approve = plan.getByRole("button", { name: s.approve });
  expect((await approve.boundingBox())!.y).toBeLessThan((await plan.locator(".plan-argo").boundingBox())!.y);
  await approve.click();
  const dialog = p.getByRole("dialog");
  for (const text of [s.confirmWhat, t.ui.common.auditNote]) await expect(dialog).toContainText(text);
  await expect(dialog.locator(".plan-argo")).toBeVisible();
});

for (const kind of ["nothingToDo", "running", "recovered", "node", "machine"] as const) {
  test(`${kind}：没有要做的，右边不留空，「为什么」铺满`, async ({ page: p, app, backend, t }) => {
    use(backend, kind);
    await app.open(page);
    await expect(p.getByRole("heading", { name: t.ui.glance.todo.title, exact: true })).toHaveCount(0);
    await expect(p.locator("#incident-plans")).toHaveCount(0);
    const [head, why] = [await box(p, "header.g-head"), await box(p, "#incident-investigation")];
    expect(Math.abs(head.x + head.width - why.x - why.width)).toBeLessThanOrEqual(1);
  });
}

test("还没好、也没有什么可做的写明没有给出建议；已经好了的不写", async ({ page: p, app, backend, t }) => {
  const none = p.locator("#incident-investigation").getByText(t.ui.glance.todo.none);
  use(backend, "nothingToDo");
  await app.open(page);
  await expect(none).toBeVisible();
  use(backend, "recovered");
  await app.open(page);
  await expect(none).toHaveCount(0);
});

test("只剩做完了的方案：横着一行，不占右边一栏，写做了什么、改回去没有", async ({ page: p, app, backend, t }) => {
  use(backend, "acted");
  await app.open(page);
  const card = p.locator("#incident-plans");
  await expect(card.getByRole("heading", { name: t.ui.incidentPage.next.plansDone })).toBeVisible();
  await expect(card.locator("summary", { hasText: t.ui.incidents.plans.status.rolled_back })).toBeVisible();
  await expectOnFirstScreen(p, card);
  expect((await card.boundingBox())!.width).toBeCloseTo((await box(p, "#incident-investigation")).width, 0);
});

test("已经好了、方案都没有执行的：不说是能执行的改动", async ({ page: p, app, backend, t }) => {
  use(backend, "recovered");
  backend.on("GET /api/v2/plans", { plans: [{ ...rollbackPlan, status: "expired" }], finishedOmitted: 0, leftover: [] });
  await app.open(page);
  await expect(p.locator("#incident-plans").getByRole("heading", { name: t.ui.incidentPage.next.plansDone })).toBeVisible();
});

test("没查过、正在查的：标题说过的不在「为什么」里再说一遍，出问题前的发布只说一次", async ({ page: p, app, backend, t }) => {
  use(backend, "running");
  await app.open(page);
  const title = await p.getByRole("heading", { level: 1 }).innerText();
  const why = p.locator("#incident-investigation");
  await expect(why).not.toContainText(title);
  await expect(why).toContainText(t.ui.incidentPage.main.firstLook);
  expect((await why.innerText()).split("3.5.6-abc1234")).toHaveLength(2);
});

test("什么都没记下的旧事件，标题说不出是什么事：在「为什么」里照旧按证据写一句", async ({ page: p, app, backend, t }) => {
  use(backend, "node");
  backend.on("GET /api/v2/aiops/incidents/{id}", { ...incidentDetail, what: null, showcase: [] });
  await app.open(page);
  await expect(p.locator("#incident-investigation .if-why", { hasText: t.ui.incidentPage.main.known })).toContainText(t.aiops.detail.signalName.apm_latency);
});

test("影响：失败了几个请求只写在标题下面，收起的那一块写副本与重启", async ({ page: p, app, t }) => {
  await app.open(page);
  const fold = p.locator("details.if-fold", { hasText: t.ui.glance.folds.effects });
  await fold.locator(":scope > summary").click();
  await expect(p.locator(".g-facts")).toContainText("1,204");
  await expect(fold.locator(".g-kv")).not.toContainText("1,204");
  await expect(fold.locator(".g-kv")).toContainText(`${incidentDetail.impact.availableReplicas} / ${incidentDetail.impact.desiredReplicas}`);
});

test("怎么传开的：线是那个服务自己的颜色、坏着的是红的；不是服务的用灰的，源头与跟着坏不另上颜色", async ({ page: p, app }) => {
  await app.open(page);
  const lane = (name: string) => p.locator(".g-lane").filter({ hasText: name });
  const stroke = (name: string, part: string) => lane(name).locator(`.g-lane-fig ${part}`).first().evaluate((el) => getComputedStyle(el).stroke);
  const tile = await lane("checkout").locator(".g-who .tile").evaluate((el) => getComputedStyle(el).backgroundColor);
  expect(await stroke("checkout", "path.ln")).toBe(tile);
  expect(await p.locator("h1 .tile").evaluate((el) => getComputedStyle(el).backgroundColor)).toBe(tile);
  const [bad, grey] = [await stroke("checkout", "path.bad"), await stroke("orders-db-0", "path.ln")];
  expect(await stroke("orders-db-0", "path.bad")).toBe(bad);
  expect(new Set([tile, bad, grey]).size).toBe(3);
  await expect(lane("orders-db-0").locator(".tile")).toHaveCount(0);
  await expect(p.locator(".g-lane .tag")).toHaveCount(0);
  expect(chain.spread.marks.some((m) => m.kind === "release")).toBe(true);
  const marks = await p.locator(".g-lane-fig .mark line").evaluateAll((all) => all.map((el) => getComputedStyle(el).stroke));
  expect(new Set(marks).size, "发布、发现、通知的竖线一个颜色").toBe(1);
});

for (const kind of Object.keys(incidentKinds) as (keyof typeof incidentKinds)[]) {
  test(`手机上不横着滚：${kind}`, async ({ page: p, app, backend }) => {
    await p.setViewportSize({ width: 390, height: 844 });
    use(backend, kind);
    await app.open(page);
    expect(await p.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
  });
}
