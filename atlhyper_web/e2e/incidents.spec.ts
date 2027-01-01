/** 事件：计划内的单独看得见；详情页第一屏就有原因与怎么办，序号与标题在同一行 */
import { ACTIVE_INCIDENT, activeIncident, chain, gitPlan, incidentDetail, investigation, notInvestigated, plannedDetail, plannedIncident, resolvedIncidents, rolledBackPlan, rollbackPlan, unverifiedPlan } from "./data/incidents";
import { infraData } from "./data/infra";
import { ago, MINUTE } from "./data/time";
import { longTrace, TRACE_ID } from "./data/telemetry";
import { Failure, type Schemas } from "./support/routes";
import { expect, test } from "./support/test";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";

const causes = investigation.findings.causes!;

test("计划内的中断收成一行、不混在故障里，点「计划内」逐件看得到", async ({ page, app, t }) => {
  await app.open(paths.incidents());
  const { tag, list } = t.ui.expected;
  const c = t.ui.incidentList;
  const faults = page.getByRole("table", { name: t.ui.incidents.table.title });
  await expect(faults.locator(`a[href="${paths.incident(ACTIVE_INCIDENT)}"]`).first()).toBeVisible();
  await expect(faults.locator(`a[href="${paths.incident(plannedIncident.id)}"]`)).toHaveCount(0);
  await expect(faults.getByText(fill(c.planned.times, { days: 30, n: 4 }), { exact: true })).toBeVisible();

  await page.getByRole("button", { name: `${tag} 1` }).click();
  await app.settled();
  const planned = page.getByRole("table", { name: list.title });
  await expect(planned.locator(`a[href="${paths.incident(plannedIncident.id)}"]`).first()).toBeVisible();
  await expect(planned.getByText(c.cause.planned)).toBeVisible();
});

test("每一行写清出了什么事、为什么；没查清的写还差什么；要的是还没好的在前", async ({ page, app, backend, t }) => {
  await app.open(paths.incidents());
  expect(backend.callsTo("GET /api/v2/aiops/incidents")[0].query.active_first).toBe("true");
  const c = t.ui.incidentList;
  const row = (id: string) => page.getByRole("row").filter({ has: page.locator(`a[href="${paths.incident(id)}"]`) }).first();
  const live = row(ACTIVE_INCIDENT);
  await expect(live.getByRole("link")).toHaveText("checkout 变慢：P95 1.24 秒，平时最多 230 毫秒");
  await expect(live.getByText(activeIncident.cause!.statement)).toBeVisible();
  await expect(live.getByText(c.stillOne, { exact: true })).toBeVisible();
  const [past, half, none] = resolvedIncidents;
  await expect(row(past.id).getByRole("link")).toHaveText("checkout 有 40% 的请求失败");
  await expect(row(half.id).getByText(fill(c.cause.gap, { s: half.cause!.gap }))).toBeVisible();
  await expect(row(none.id).getByText(c.cause.none, { exact: true })).toBeVisible();
  await expect(row(none.id).getByText(t.ui.incidents.stateLost)).toBeVisible();
});

test("手机上也写坏了多久，图标和标题在同一行", async ({ page, app, t }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await app.open(paths.incidents());
  const live = page.locator(".g-ev.still").first();
  await expect(live.getByText(fill(t.ui.incidentList.still, { d: "41 分钟" }))).toBeVisible();
  const [tile, title] = [(await live.locator(".tile").boundingBox())!, (await live.locator(".what-line > a").boundingBox())!];
  expect(tile.x + tile.width).toBeLessThan(title.x);
  expect(tile.y).toBeLessThan(title.y + title.height);
});

test("牵连的几处合成一行，点开看是谁、怎么了；点这一行别处仍打开那一件", async ({ page, app, t }) => {
  await app.open(paths.incidents());
  const c = t.ui.incidentList;
  await page.getByRole("button", { name: fill(c.fold, { n: 2 }) }).click();
  const web = page.getByRole("listitem").filter({ has: page.locator(`a[href="${paths.incident("inc-1002")}"]`) });
  await expect(web).toContainText("4.6% 的请求失败");
  const cause = (await page.getByText(activeIncident.cause!.statement).boundingBox())!;
  await page.mouse.click(cause.x + 5, cause.y + 5);
  await expect(page).toHaveURL(new RegExp(`${paths.incident(ACTIVE_INCIDENT)}$`));
});

test.describe("没登录的人看列表", () => {
  test.use({ viewer: "guest" });
  test("没有权限看结论：整列只写查没查清，一处写明要什么权限", async ({ page, app, t }) => {
    await app.open(paths.incidents());
    const c = t.ui.incidentList;
    await expect(page.getByText(c.hidden.split("{need}")[0])).toHaveCount(1);
    await expect(page.getByText(activeIncident.cause!.statement)).toHaveCount(0);
    await expect(page.getByText(c.cause.state.found, { exact: true }).first()).toBeVisible();
  });
});

test("反复出事的对象在「更多统计」里：同名的入口与工作负载写出类型，分得开", async ({ page, app, t }) => {
  await app.open(paths.incidents());
  await page.getByText(t.ui.incidentList.statsHint).click();
  const { recurring, subjectType } = t.ui.incidents;
  const card = page.locator(".card", { has: page.getByRole("heading", { name: new RegExp(`^${recurring.title}`) }) });
  await expect(card.getByText(`${subjectType.ingress} · shop · `, { exact: false })).toHaveCount(1);
  await expect(card.getByText(`${subjectType.deployment} · shop · `, { exact: false })).toHaveCount(1);
});

test("一次请求慢在哪：默认只画最费时的一条路，其余收成一行，点开看全；链路详情页照旧画全", async ({ page, app, backend, t }) => {
  backend.on("GET /api/v2/observe/traces/{id}", { message: "ok", data: longTrace });
  const d = t.ui.traces.detail;
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const chart = page.locator(".card", { hasText: t.ui.glance.proof.slow }).locator(".trace-steps");
  await expect(chart.locator(".trace-step")).toHaveCount(4);
  await expect(chart.getByText(d.slowest, { exact: true })).toHaveCount(1);
  await chart.getByRole("button", { name: fill(d.otherSteps, { n: 41, ms: "180 毫秒" }) }).click();
  await expect(chart.locator(".trace-step")).toHaveCount(45);
  await chart.getByRole("button", { name: d.onlySlowPath }).click();
  await expect(chart.locator(".trace-step")).toHaveCount(4);
  await app.open(paths.trace(TRACE_ID));
  await expect(page.locator(".trace-step")).toHaveCount(45);
});

test("没查过的事件：标题说过的不再说一遍，不写内部的话；一起打不开的几个写网址", async ({ page, app, backend, t }) => {
  const down = (host: string): Schemas["IncidentWhat"] => ({ ...activeIncident.what!, kind: "unreachable", signal: "alert_condition", reason: "probe.consecutive_failures", host, number: null, operation: null });
  const member = (id: string, name: string, namespace: string, host: string): Schemas["AIOpsIncidentLinkRef"] => ({ incidentId: id, subject: `${namespace}/ingress/${name}`, subjectType: "ingress", subjectNamespace: namespace, subjectName: name, state: "incident", severity: "critical", startedAt: activeIncident.startedAt, what: down(host) });
  backend.on("GET /api/v2/aiops/incidents/{id}/investigation", notInvestigated);
  backend.on("GET /api/v2/aiops/incidents/{id}", {
    ...incidentDetail, subject: "shop/ingress/web", subjectType: "ingress", subjectName: "web", what: down("shop.example.com"), showcase: [], impacts: [],
    coGroup: { id: ACTIVE_INCIDENT, representative: true, size: 3, ongoing: 3, apps: 0, alike: true, kind: "simultaneous", release: null, shared: null, windowSeconds: 120, members: [member(ACTIVE_INCIDENT, "web", "shop", "shop.example.com"), member("inc-2", "web", "staging", "staging.example.com"), member("inc-3", "web", "tools", "")] },
  });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("3 个网址从外面打不开");
  await expect(page.locator(".content").getByText("3 个网址从外面打不开")).toHaveCount(1);
  await expect(page.getByText(t.ui.incidentPage.main.known, { exact: true })).toHaveCount(0);
  await expect(page.getByText("满足告警条件", { exact: false })).toHaveCount(0);
  const group = page.locator("#incident-cogroup");
  // 收在「别的」里面的一块：里外两层都点开
  for (const fold of await page.locator("details", { has: group }).all()) await fold.locator(":scope > summary").click();
  for (const name of ["shop.example.com", "staging.example.com", "tools/web"]) await expect(group.getByText(name, { exact: true })).toBeVisible();
});

test("反复出现：数的是几个对象，一个对象一行，写几天里几次、怎么算的", async ({ page, app, t }) => {
  const c = t.ui.incidentList;
  await app.open(paths.incidents());
  const chip = page.getByRole("button", { name: c.filters.repeated });
  await expect(chip).toContainText(fill(c.objects, { n: 2 }));
  await chip.click();
  await app.settled();
  await expect(page.getByText("30 天里 23 次，上一起", { exact: false })).toBeVisible();
  await expect(page.getByText("30 天里 3 次，都在这一件里", { exact: false })).toBeVisible();
  await expect(page.locator(".card-ft")).toContainText(fill(c.repeatedHint, { days: 30, n: 3, again: 7 }));
});

test("「怎么办」逐条：等批准的方案在它上面，建成了方案的不再列一遍；序号和标题在同一行", async ({ page, app, t }) => {
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const todo = page.locator(".g-todo");
  const plans = page.locator("#incident-plans");
  await expect(plans.getByRole("heading", { name: t.ui.glance.todo.planWaiting[""] })).toBeVisible();
  await expect(plans.getByText(rollbackPlan.title, { exact: true })).toBeVisible();
  await expect(todo).not.toContainText(rollbackPlan.title);
  expect((await plans.boundingBox())!.y).toBeLessThan((await todo.boundingBox())!.y);
  for (const title of ["Raise the memory limit of orders-db"]) {
    const item = todo.getByRole("listitem").filter({ hasText: title }).last();
    const [row, text] = [(await item.boundingBox())!, (await item.getByText(title, { exact: true }).boundingBox())!];
    expect(text.y - row.y, `「${title}」前面的序号没有单独占一行`).toBeLessThan(text.height / 2);
  }
});

test("方案归 Argo CD 管：写去哪改、改什么，不给批准按钮，也不说由 AtlHyper 执行", async ({ page, app, backend, t }) => {
  backend.on("GET /api/v2/plans", { plans: [gitPlan], finishedOmitted: 0, leftover: [] });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const s = t.ui.incidents.plans;
  const card = page.locator("#incident-plans");
  await expect(card.getByRole("heading", { name: t.ui.glance.todo.planWaiting.git })).toBeVisible();
  await card.locator(".hint > summary").click();
  await expect(card.getByText(s.manual.hint)).toBeVisible();
  const plan = card.locator(".plan").filter({ hasText: gitPlan.title });
  await expect(plan.getByText(s.manual.todo.git, { exact: true })).toHaveCount(2); // 状态与进度里那一步
  await expect(plan).toContainText(gitPlan.argo!.path);
  await expect(plan).toContainText(gitPlan.argo!.gitEdits[0].value);
  await expect(plan.getByRole("button", { name: s.approve })).toHaveCount(0);
  await expect(plan.getByRole("button", { name: s.keep })).toBeVisible();
  await expect(card).not.toContainText(s.status.proposed);
});

test("事件详情：不用滚动就看得到原因与怎么办；改代码的建议写出改哪几个字", async ({ page, app, t }) => {
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const fold = page.viewportSize()!.height;
  for (const text of [causes.direct.statement, causes.root.statement, t.ui.glance.todo.planWaiting[""]]) {
    const box = (await page.getByText(text).first().boundingBox())!;
    expect(box.y + box.height, `「${text}」在第一屏`).toBeLessThan(fold);
  }
  await expect(page.getByText("LIMIT 50", { exact: false }).first()).toBeVisible();
});

test("事件详情：标题说出了什么事；红的只到真的好了为止；没有单独检查过的不说没问题", async ({ page, app, t }) => {
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const c = t.ui.glance.spread;
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("checkout 变慢：P95 1.24 秒，平时最多 230 毫秒");
  const row = (name: string) => page.locator(".g-lane").filter({ hasText: name });
  const width = async (name: string) => (await row(name).locator("clipPath rect").getAttribute("width"))!;
  expect(Number(await width("orders-db-0")), "好了之后不再是红的").toBeLessThan(Number(await width("checkout")) / 2);
  await expect(row("orders-db-0")).toContainText("0 / 1");
  await expect(page.getByText(c.unchecked.replace("{names}", "").trim(), { exact: false })).toBeVisible();
  await expect(page.getByText(c.checked.replace("{names}", "").trim(), { exact: false })).not.toContainText("mysql:orders");
});

test("事件详情：计划内的先说不是故障、为什么断，不摆调查结论", async ({ page, app, t }) => {
  await app.open(paths.incident(plannedIncident.id));
  await expect(page.getByText(t.ui.expected.tag, { exact: true }).first()).toBeVisible();
  await expect(page.getByText(plannedDetail.expectedRelease!.to, { exact: false }).first()).toBeVisible();
  await expect(page.getByText(causes.direct.statement)).toHaveCount(0);
});

test("事件详情：有结果的方案收成一行，点开写清哪个服务没达标、读到多少；改回后还没恢复也看得见", async ({ page, app, t }) => {
  await app.open(paths.incident(ACTIVE_INCIDENT));
  await expect(page.locator(".plan").filter({ hasText: rolledBackPlan.title })).toBeHidden();
  await page.locator("summary", { hasText: rolledBackPlan.title }).click();
  const plan = page.locator(".plan").filter({ hasText: rolledBackPlan.title });
  const s = t.ui.incidents.plans;
  await expect(plan.getByText(s.status.rolled_back)).toBeVisible();
  const unmet = (v: string) => s.unmet.notMet["service.p99_ms"].replace("{service}", "payment").replace("{v}", v).replace("{limit}", "300");
  await expect(plan.getByText(unmet("1240"))).toBeVisible();
  await expect(plan.getByText(s.afterRollback.not_recovered)).toBeVisible();
  await expect(plan.getByText(unmet("980"))).toBeVisible();
  await expect(plan).not.toContainText(s.codes.changed_elsewhere);
});

test("改回后还没恢复的那一句用警示色，和旁边的说明分得开", async ({ page, app, t }) => {
  await app.open(paths.incident(ACTIVE_INCIDENT));
  await page.locator("summary", { hasText: rolledBackPlan.title }).click();
  const plan = page.locator(".plan").filter({ hasText: rolledBackPlan.title });
  const s = t.ui.incidents.plans;
  const color = (text: string) => plan.getByText(text).first().evaluate((el) => getComputedStyle(el).color);
  expect(await color(s.afterRollback.not_recovered)).not.toBe(await color(s.facts.criteria.not_met));
});

test("自动调查排着队：写明在排队、同时最多几起，可以现在就查；轮到了才说正在查", async ({ page, app, backend, t }) => {
  const m = t.ui.incidentPage.main;
  const running = { ...notInvestigated, status: "running" as const, startedAt: ago(2 * MINUTE) };
  const startNow = page.getByRole("button", { name: t.ui.incidents.investigation.start, exact: true });
  backend.on("GET /api/v2/aiops/incidents/{id}/investigation", { ...running, queuedBehind: 3 });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  await expect(page.getByRole("heading", { name: m.queued.split("{d}")[0] })).toBeVisible();
  await expect(page.getByText(m.queuedWhy.replace("{n}", "3"))).toBeVisible();
  await expect(startNow).toBeVisible();

  backend.on("GET /api/v2/aiops/incidents/{id}/investigation", running);
  await page.reload();
  await expect(page.getByRole("heading", { name: m.running.split("{d}")[0] })).toBeVisible();
  await expect(startNow).toHaveCount(0);
});

const waitingPlan = {
  ...rolledBackPlan, id: "plan-703", status: "executing" as const, withdrawable: true, confirmedBy: "" as const, afterRollback: "" as const, steps: rolledBackPlan.steps.slice(0, 2),
};

test("批准了、指令还没被取走的方案能撤回；撤回后写明没有执行、不再写进度", async ({ page, app, backend, t }) => {
  const s = t.ui.incidents.plans;
  const at = waitingPlan.steps[1].at;
  const withdrawn = { ...waitingPlan, status: "withdrawn" as const, withdrawable: false, steps: [...waitingPlan.steps, { at, status: "withdrawn", actor: "bob", commandId: "cmd-81", code: "withdrawn" as const, unmet: [], note: "", takenOver: null }] };
  backend.on("GET /api/v2/plans", { plans: [waitingPlan], finishedOmitted: 0, leftover: [] });
  backend.on("POST /api/v2/plans/{id}/withdraw", () => {
    backend.on("GET /api/v2/plans", { plans: [withdrawn], finishedOmitted: 0, leftover: [] });
    return withdrawn;
  });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const plan = page.locator(`#plan-${waitingPlan.id}`);
  await plan.getByRole("button", { name: s.withdraw, exact: true }).click();
  await expect(plan.getByText(s.status.withdrawn, { exact: true })).toBeVisible();
  await expect(plan.getByText(s.codes.withdrawn)).toBeVisible();
  await expect(plan.locator(".flow4")).toHaveCount(0);
  await expect(plan.getByRole("button", { name: s.withdraw, exact: true })).toHaveCount(0);
  expect(backend.callsTo("POST /api/v2/plans/{id}/withdraw")).toHaveLength(1);
});

test("撤回时指令刚被取走：如实说撤不掉，方案照常", async ({ page, app, backend, consoleErrors, t }) => {
  const s = t.ui.incidents.plans;
  backend.on("GET /api/v2/plans", { plans: [waitingPlan], finishedOmitted: 0, leftover: [] });
  backend.on("POST /api/v2/plans/{id}/withdraw", () => new Failure(409, { error: "taken", code: "plan_command_taken" }));
  await app.open(paths.incident(ACTIVE_INCIDENT));
  await page.locator(`#plan-${waitingPlan.id}`).getByRole("button", { name: s.withdraw, exact: true }).click();
  await expect(page.getByText(s.errors.plan_command_taken)).toBeVisible();
  consoleErrors.length = 0;
});

test("取走之后事件才恢复：写明改动照常执行、恢复不一定是它的作用", async ({ page, app, backend, t }) => {
  const at = waitingPlan.steps[1].at;
  const step = (code: "" | "recovered_after_taken" | "rollout_done") => ({ at, status: "watching", actor: "atlhyper", commandId: code ? "" : "cmd-81", code, unmet: [], note: "", takenOver: null });
  backend.on("GET /api/v2/plans", { plans: [{ ...waitingPlan, status: "watching", withdrawable: false, steps: [...waitingPlan.steps, step(""), step("recovered_after_taken"), step("rollout_done")] }], finishedOmitted: 0, leftover: [] });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  await expect(page.locator(`#plan-${waitingPlan.id}`).getByText(t.ui.incidents.plans.codes.recovered_after_taken)).toBeVisible();
});

test("下结论之后才到、与结论相反的回执：结论照旧写着，另写明待核实与收到了什么", async ({ page, app, backend, t }) => {
  const s = t.ui.incidents.plans;
  const at = waitingPlan.steps[1].at;
  const step = (status: string, code: "" | "changed_elsewhere" | "criteria_met" | "late_failure") => ({ at, status, actor: "atlhyper", commandId: "cmd-81", code, unmet: [], note: "", takenOver: null });
  const verify = { ...waitingPlan, status: "succeeded" as const, withdrawable: false, confirmedBy: "current_value" as const, needsVerification: "receipt_contradicts" as const, facts: { execution: "current_value" as const, criteria: "met" as const, rollback: "" as const, recovery: "unclear" as const },
    steps: [...waitingPlan.steps, step("watching", ""), step("succeeded", "criteria_met"), step("succeeded", "late_failure")] };
  backend.on("GET /api/v2/plans", { plans: [verify], finishedOmitted: 0, leftover: [] });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const plan = page.locator(`#plan-${waitingPlan.id}`);
  await expect(plan.getByText(s.status.succeeded, { exact: true })).toBeVisible();
  await expect(plan.getByText(s.needsVerification.receipt_contradicts)).toBeVisible();
  await expect(plan.getByText(s.codes.late_failure)).toBeVisible();
  // 三件事各说各的：指标达标、指令没有回执、恢复说不清
  await expect(plan.getByText(s.facts.execution.current_value)).toBeVisible();
  await expect(plan.locator(".plan-facts").getByText(s.facts.criteria.met, { exact: true })).toBeVisible();
  await expect(plan.getByText(s.facts.recovery.unclear)).toBeVisible();
});

test("执行结果没传回来的方案：写明没有自动改回；核实要选生效没有、写一句，记下后待核实消失", async ({ page, app, backend, t }) => {
  const s = t.ui.incidents.plans;
  const at = unverifiedPlan.steps[3].at;
  const verified = { ...unverifiedPlan, needsVerification: "" as const, verifyAbout: "" as const, verifiable: false, verifyNoteMax: 0,
    steps: [...unverifiedPlan.steps, { at, status: "failed", actor: "bob", commandId: "", code: "verified_not_effective" as const, unmet: [], note: "The limit is still 500m", takenOver: null }] };
  backend.on("GET /api/v2/plans", { plans: [unverifiedPlan], finishedOmitted: 0, leftover: [] });
  backend.on("POST /api/v2/plans/{id}/verify", () => {
    backend.on("GET /api/v2/plans", { plans: [verified], finishedOmitted: 0, leftover: [] });
    return verified;
  });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const plan = page.locator(`#plan-${unverifiedPlan.id}`);
  await expect(plan.getByText(s.needsVerification.result_unknown)).toBeVisible();
  await expect(plan.getByText(s.facts.execution.unknown)).toBeVisible();
  await plan.getByRole("button", { name: s.verify.open, exact: true }).click();
  const dialog = page.getByRole("dialog");
  const submit = dialog.getByRole("button", { name: s.verify.submit, exact: true });
  await expect(submit).toBeDisabled();
  await dialog.getByRole("button", { name: s.verify.outcome.not_effective, exact: true }).click();
  await expect(submit).toBeDisabled();
  await dialog.getByRole("textbox").fill("The limit is still 500m");
  await submit.click();
  await expect(plan.getByText("The limit is still 500m")).toBeVisible();
  await expect(plan.getByText(s.codes.result_unverified)).toBeVisible();
  await expect(plan.getByText(s.needsVerification.result_unknown)).toHaveCount(0);
  await expect(plan.getByRole("button", { name: s.verify.open, exact: true })).toHaveCount(0);
  expect(backend.callsTo("POST /api/v2/plans/{id}/verify").map((c) => c.body)).toEqual([{ outcome: "not_effective", note: "The limit is still 500m" }]);
  // 刚写完的不在眼前收起来；下次再打开页面才收成一行
  await expect(page.locator("summary", { hasText: unverifiedPlan.title })).toHaveCount(0);
  await app.open(paths.incident(ACTIVE_INCIDENT));
  await expect(page.locator("summary", { hasText: unverifiedPlan.title })).toBeVisible();
  await expect(plan).toBeHidden();
});

test("批准前看得到同一对象上一次还没核实：卡片与确认弹窗都写，点得过去；人仍能批准", async ({ page, app, backend, t }) => {
  const s = t.ui.incidents.plans;
  const next = { ...rollbackPlan, argo: null, gaps: [{ need: "previous_verified" as const, unverified: false }],
    previousUnverified: [{ planId: unverifiedPlan.id, incidentId: "inc-before-501", source: "investigation" as const, endedAt: unverifiedPlan.updatedAt, reason: "result_unknown" as const }] };
  backend.on("GET /api/v2/plans", { plans: [next], finishedOmitted: 0, leftover: [] });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const plan = page.locator(`#plan-${next.id}`);
  await expect(plan.getByText(s.verify.why.result_unknown)).toBeVisible();
  await expect(plan.getByRole("link", { name: s.verify.toPrevious })).toHaveAttribute("href", `${paths.incident("inc-before-501")}#plan-${unverifiedPlan.id}`);
  await plan.getByRole("button", { name: s.approve, exact: true }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByText(s.verify.why.result_unknown)).toBeVisible();
  await expect(dialog.getByRole("button", { name: s.approve, exact: true })).toBeEnabled();
});

test("换镜像的方案，镜像仓库和现在的不同：卡片与确认弹窗都写出两边；仓库相同的不写；人仍能批准", async ({ page, app, backend, t }) => {
  const repositoryChange = { from: "docker.io/example/checkout", to: "ghcr.io/examp1e/checkout" };
  const other = { ...rollbackPlan, argo: null, title: "Use the patched image", repositoryChange, change: { ...rollbackPlan.change, kind: "update_image" as const, image: "ghcr.io/examp1e/checkout:3.5.7" } };
  const same = { ...other, id: "plan-same", title: "Newer tag", repositoryChange: null };
  backend.on("GET /api/v2/plans", { plans: [other, same], finishedOmitted: 0, leftover: [] });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const s = t.ui.incidents.plans;
  const line = fill(s.repositoryChange, repositoryChange);
  await expect(page.locator(`#plan-${other.id}`).getByText(line)).toBeVisible();
  await expect(page.locator("#plan-plan-same").getByText(repositoryChange.from)).toHaveCount(0);
  await page.locator(`#plan-${other.id}`).getByRole("button", { name: s.approve, exact: true }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByText(line)).toBeVisible();
  await expect(dialog.getByRole("button", { name: s.approve, exact: true })).toBeEnabled();
});

test("调查给的方案写明凭的是哪一条；指不到依据的写明缺什么，人仍能批准", async ({ page, app, backend, t }) => {
  const s = t.ui.incidents.plans;
  const base = { ...rollbackPlan, argo: null };
  const bare = { ...base, id: "plan-706", evidence: [], gaps: [{ need: "change_evidence" as const, unverified: false }] };
  backend.on("GET /api/v2/plans", { plans: [base, bare], finishedOmitted: 0, leftover: [] });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  await expect(page.locator(`#plan-${base.id}`).getByText(rollbackPlan.evidence![0].basis)).toBeVisible();
  const plan = page.locator(`#plan-${bare.id}`);
  await expect(plan.getByText(s.gaps.need.change_evidence)).toBeVisible();
  await expect(plan.getByRole("button", { name: s.approve, exact: true })).toBeEnabled();
});

test("待核实的改动在总览与事件列表上看得见，能就地核实；没有时不出这一块", async ({ page, app, backend, t }) => {
  const s = t.ui.incidents.plans.verify;
  const title = s.listTitle.replace("{n}", "1");
  await app.open("/");
  await expect(page.getByText(title)).toHaveCount(0);
  backend.on("GET /api/v2/plans", ({ query }) => ({ plans: query.get("needs_verification") === "true" ? [unverifiedPlan] : [], finishedOmitted: 0, leftover: [] }));
  for (const path of ["/", paths.incidents()]) {
    await app.open(path);
    const card = page.locator(".card").filter({ hasText: title });
    await expect(card.getByText(t.ui.incidents.plans.needsVerification.result_unknown)).toBeVisible();
    await expect(card.getByRole("button", { name: s.open, exact: true })).toBeVisible();
    await expect(card.getByRole("link", { name: s.toIncident })).toHaveAttribute("href", `${paths.incident(ACTIVE_INCIDENT)}#plan-${unverifiedPlan.id}`);
  }
});

const LEFT_INCIDENT = "inc-before-501";
const leftover = {
  ...rolledBackPlan, id: "plan-640", incidentId: LEFT_INCIDENT, title: "Add one replica to checkout", status: "failed" as const, afterRollback: "" as const,
  steps: rolledBackPlan.steps.slice(0, 3).concat({ ...rolledBackPlan.steps[3], status: "failed", code: "incident_reopened" }),
};

test("事件详情：上一起事件留下、没有改回的改动看得到，点得过去；更早结束的几份写明没列", async ({ page, app, backend, t }) => {
  backend.on("GET /api/v2/plans", { plans: [rolledBackPlan], finishedOmitted: 7, leftover: [leftover] });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const n = t.ui.incidentPage.next;
  await expect(page.getByText(n.omitted.replace("{n}", "7"))).toBeVisible();
  const block = page.locator(".if-plans").filter({ hasText: n.leftover });
  await expect(block.getByText(leftover.title)).toBeVisible();
  await expect(block.getByText(t.ui.incidents.plans.codes.incident_reopened)).toBeVisible();
  await expect(block.getByRole("link", { name: n.leftoverFrom })).toHaveAttribute("href", paths.incident(LEFT_INCIDENT));
});

test("事件详情：方案没读到时写没取到，不当成没有方案", async ({ page, app, backend, consoleErrors, t }) => {
  backend.on("GET /api/v2/plans", () => new Failure(400, { error: "bad request", code: "invalid_params" }));
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const block = page.locator("#incident-plans").filter({ hasText: t.ui.incidentPage.next.plans });
  await expect(block.getByText(t.ui.states.loadFailed)).toBeVisible();
  consoleErrors.length = 0;
});

test("容量：已有方案的建议点得到那一份", async ({ page, app, backend, t }) => {
  const plan = { ...rolledBackPlan, id: "plan-cap", incidentId: "", source: "capacity" as const, title: "" };
  const table = infraData["GET /api/v2/capacity/rightsizing"];
  backend.on("GET /api/v2/capacity/rightsizing", { ...table, plans: [plan], items: table.items.map((it, i) => (i === 0 ? { ...it, planOpen: true, openPlanId: plan.id } : it)) });
  await app.open(paths.capacity());
  await page.getByRole("link", { name: t.ui.capacity.rightsizing.openPlan }).click();
  await expect(page.locator(`#plan-${plan.id}`)).toBeInViewport();
});

test("事件详情：没查完事件就恢复了的结论，在原因上面写明按几点的情况查的", async ({ page, app, backend, t }) => {
  backend.on("GET /api/v2/aiops/incidents/{id}/investigation", { ...investigation, outdated: "recovered", adviceStatus: "recovered", adviceChangedAt: investigation.startedAt });
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const [before, after] = t.ui.incidentPage.main.asOf.recovered.split("{time}");
  const note = page.getByRole("status").filter({ hasText: after });
  await expect(note).toBeVisible();
  await expect(note).toContainText(before);
  const cause = page.getByText(causes.direct.statement).first();
  expect((await note.boundingBox())!.y).toBeLessThan((await cause.boundingBox())!.y);
});

test("复盘：草稿之后又有新的调查、又复发了写在稿上；有人改过的稿重新起草要先确认", async ({ page, app, backend, t }) => {
  const s = t.ui.incidents.postmortem;
  const draft = {
    autoSkipped: null, groupedWith: "", groupKind: "" as const, linkedTo: "", incidentId: resolvedIncidents[0].id, clusterId: activeIncident.clusterId, status: "draft" as const, required: true, ready: true,
    times: { detectSeconds: 60, notifySeconds: 95, ackSeconds: null, recoverSeconds: 900, lostClosedAt: null },
    sections: { summary: "Checkout was slow for 15 minutes.", impact: "", rootCause: "", recovery: "", improvements: [] }, actionItems: [],
    draftedBy: { model: "m1", at: investigation.startedAt, evidenceAt: investigation.evidenceAt, reportId: 301 }, draftStale: true, draftStaleBy: ["new_investigation" as const, "recurred" as const], edited: true,
    drafting: false, draftError: "", confirmedBy: "", confirmedAt: "", updatedAt: investigation.startedAt,
  };
  backend.on("GET /api/v2/aiops/incidents/{id}/postmortem", draft);
  backend.on("POST /api/v2/aiops/incidents/{id}/postmortem/draft", { ...draft, drafting: true });
  await app.open(paths.incident(resolvedIncidents[0].id));
  const card = page.locator("details").filter({ hasText: s.title }).filter({ has: page.locator(".pm") }).last();
  await card.locator("summary").first().click();
  const note = card.getByRole("status");
  await expect(note).toContainText(s.draftStaleBy.new_investigation);
  await expect(note).toContainText(s.draftStaleBy.recurred);

  await card.getByRole("button", { name: s.redraft }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByText(s.redraftBody)).toBeVisible();
  expect(backend.callsTo("POST /api/v2/aiops/incidents/{id}/postmortem/draft")).toHaveLength(0);
  await dialog.getByRole("button", { name: s.redraft }).click();
  await app.settled();
  expect(backend.callsTo("POST /api/v2/aiops/incidents/{id}/postmortem/draft").map((c) => c.body)).toEqual([{ replaceEdited: true }]);
});

test("故障链还没取到时先画事件自己的变化，取到后把有关的变更排进来；取失败时写明缺的是什么", async ({ page, backend, consoleErrors, t }) => {
  const w = t.ui.incidentPage.timeline;
  const card = page.locator("details").filter({ has: page.locator("summary", { hasText: t.ui.glance.folds.timeline }) }).last();
  let answer = () => {};
  const waiting = new Promise<void>((resolve) => (answer = resolve));
  backend.on("GET /api/v2/aiops/incidents/{id}/chain", async () => {
    await waiting;
    return chain;
  });
  await page.goto(paths.incident(ACTIVE_INCIDENT));
  const opened = card.locator(".if-tl > li");
  await card.locator("summary").first().click();
  await expect(opened).toHaveCount(incidentDetail.timelineView.length);
  await expect(card.getByText(w.changesLoading)).toBeVisible();

  answer();
  await expect(opened).toHaveCount(chain.timeline.length);
  await expect(card.getByText(w.changesLoading)).toHaveCount(0);

  await page.route("**/chain", (route) => route.fulfill({ status: 500, json: { error: "timeout" } }));
  await page.reload();
  await card.locator("summary").first().click();
  await expect(card.getByText(w.changesFailed)).toBeVisible();
  await expect(opened).toHaveCount(incidentDetail.timelineView.length);
  consoleErrors.length = 0; // 故意取失败的那几次
});
