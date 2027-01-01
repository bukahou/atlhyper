/**
 * 不在 K8s 里的机器：基础设施里的那张表、加一台、一台的详情、设置里的登记与「⋯」。
 */
import { infraData } from "./data/infra";
import type { Page } from "@playwright/test";
import type { getTranslations } from "@/i18n";
import { installCommand, REMOVE_COMMAND, RUN_PREFIX, updateCommand } from "@/lib/machine-command";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { machine, machineDetail, machineList, machineLogs, machines, MACHINE_TOKEN, SILENT, WITH_DOCKER } from "./data/machines";
import { ago, MINUTE, NOW } from "./data/time";
import { addProbe } from "./support/page-checks";
import { Failure } from "./support/routes";
import { expect, test } from "./support/test";

type Texts = ReturnType<typeof getTranslations>;

const LIST = "GET /api/v2/machines";
const ROWS = "GET /api/v2/observe/machines";
const ONE = "GET /api/v2/machines/{id}";
const ADD = "POST /api/v2/machines";
const ROTATE = "POST /api/v2/machines/{id}/token";

const table = (page: Page, name: string) => page.getByRole("table", { name });
const openMenu = (page: Page, t: Texts, name: string) => page.getByRole("button", { name: fill(t.ui.machines.menu.open, { name }), exact: true }).click();
const command = (page: Page) => page.locator(".modal code.token").first();
const layoutOf = (page: Page) => page.evaluate(() => ({ sideways: window.pageProbe.sideways(), cut: window.pageProbe.cut(), overlapping: window.pageProbe.overlapping() }));
const CLEAN = { sideways: [], cut: [], overlapping: [] };

for (const language of ["zh", "ja", "en"] as const) {
  for (const width of [1440, 400]) {
    test.describe(`${language} · ${width} 宽`, () => {
      test.use({ language, viewport: { width, height: 1000 } });
      test.beforeEach(({ page }) => addProbe(page));

      test("加一台：填名字、给命令、装好了自己变成收到了", async ({ page, app, backend, consoleErrors, t }) => {
        const s = t.ui.machines;
        const added = machine("backup-02", { state: "waiting", lastSeenAt: null, os: "", cpuCores: 0, memoryBytes: 0, cpuPct: null, memoryPct: null, diskPct: null, createdAt: NOW, tokenIssuedAt: ago(1) });
        let now = added;
        backend.on(ONE, ({ params }) => machineDetail(params.id === now.id ? now : machines[0]));
        backend.on(ADD, () => new Failure(409, { error: "x", code: "invalid_params", field: "name", problem: "taken" }));
        await app.open(paths.infra());
        await page.getByRole("button", { name: s.add }).click();
        const dialog = page.locator(".modal");
        await dialog.locator("input.mono").fill("backup-01");
        await dialog.getByRole("button", { name: s.form.next }).click();
        await expect(dialog).toContainText(s.form.problems.taken);
        expect(await layoutOf(page)).toEqual(CLEAN);

        backend.on(ADD, { machine: added, token: MACHINE_TOKEN });
        await dialog.locator("input.mono").fill("backup-02");
        await expect(dialog).not.toContainText(s.form.problems.taken);
        await dialog.getByRole("button", { name: s.collect.level.all, exact: true }).click();
        await dialog.locator("textarea").fill("/var/log/a.log\n\n /srv/*/b.log ");
        await dialog.getByLabel(s.form.sometimesOff).check();
        await dialog.getByRole("button", { name: s.form.next }).click();
        await expect(dialog).toContainText(fill(s.install.title, { name: "backup-02" }));
        expect(backend.callsTo(ADD).at(-1)?.body).toEqual({ clusterId: "demo", name: "backup-02", sometimesOff: true, collect: { logs: "all", docker: true, apps: false, programs: true, files: ["/var/log/a.log", "/srv/*/b.log"] } });
        // 地址是打开网页用的这个；测试的网页开在 127.0.0.1 上，正好是别的机器连不到的那一种
        const origin = new URL(page.url()).origin;
        await expect(command(page)).toHaveText(installCommand(origin, MACHINE_TOKEN));
        await expect(dialog).toContainText(fill(s.install.ownComputer, { address: origin }));
        const address = dialog.locator("input.mono");
        await address.fill("http://192.0.2.10:8080/");
        await expect(command(page)).toHaveText(installCommand("http://192.0.2.10:8080", MACHINE_TOKEN));
        await expect(dialog).toContainText(s.install.plain);
        await address.fill("example");
        await expect(dialog).toContainText(s.install.addressInvalid);
        await expect(dialog).not.toContainText(MACHINE_TOKEN);
        await address.fill("https://atlhyper.example.com");
        await expect(command(page)).toHaveText(installCommand("https://atlhyper.example.com", MACHINE_TOKEN));
        await expect(dialog.locator(".mnote")).toHaveCount(0);
        await expect(dialog).toContainText(fill(s.install.waiting, { name: "backup-02" }));
        expect(await layoutOf(page)).toEqual(CLEAN);

        // 数据到了，这里自己变
        now = { ...added, state: "ok", os: "Ubuntu 24.04.1 LTS", cpuCores: 4, memoryBytes: 8 * 1024 ** 3, lastSeenAt: NOW, tokenIssuedAt: added.tokenIssuedAt };
        await page.evaluate(() => window.dispatchEvent(new Event("visibilitychange")));
        await expect(dialog.getByRole("status")).toContainText(fill(s.install.received, { os: "Ubuntu 24.04.1 LTS", cores: 4, memory: "8 GiB" }), { timeout: 20_000 });
        expect(await layoutOf(page)).toEqual(CLEAN);
        // 令牌没有留在别处
        await dialog.getByRole("button", { name: t.ui.common.close }).click();
        await expect(dialog).toHaveCount(0);
        expect(await page.evaluate((token) => document.documentElement.outerHTML.includes(token) || Object.values(localStorage).some((v) => v.includes(token)), MACHINE_TOKEN)).toBe(false);
        consoleErrors.length = 0;
      });

      test("设置：谁登记的、令牌换过没有、最近一次；「⋯」里换令牌、标平时会关机、吊销", async ({ page, app, backend, consoleErrors, t }) => {
        const s = t.ui.machines;
        await app.open(paths.settings("clusters"));
        const rows = table(page, s.settings.title).locator(".tr:not(.th)");
        await expect(rows).toHaveCount(machines.length);
        await expect(rows.filter({ hasText: "report-vm" })).toContainText("01-30"); // 令牌换过的那一天
        await expect(rows.filter({ hasText: "old-vm" })).toContainText(s.settings.never);
        expect(await layoutOf(page)).toEqual(CLEAN);

        backend.on(ROTATE, { machine: { ...machines[0], tokenIssuedAt: NOW }, token: MACHINE_TOKEN });
        await openMenu(page, t, "backup-01");
        await page.getByRole("button", { name: s.menu.rotate, exact: true }).click();
        const dialog = page.locator(".modal");
        await expect(dialog).toContainText(fill(s.rotate.body, { name: "backup-01" }));
        await dialog.getByRole("button", { name: s.rotate.confirm }).click();
        await expect(command(page)).toContainText(MACHINE_TOKEN);
        // 换之前就有数据：不能马上说收到了
        await expect(dialog.getByRole("status")).toContainText(fill(s.install.waitingAgain, { name: "backup-01" }));
        expect(await layoutOf(page)).toEqual(CLEAN);
        await dialog.getByRole("button", { name: t.ui.common.close }).click();

        backend.on("DELETE /api/v2/machines/{id}", () => undefined as never);
        await openMenu(page, t, "old-vm");
        await page.getByRole("button", { name: s.menu.revoke, exact: true }).click();
        await expect(dialog).toContainText(REMOVE_COMMAND);
        expect(await layoutOf(page)).toEqual(CLEAN);
        backend.on(LIST, machineList(machines.filter((m) => m.name !== "old-vm")));
        await dialog.getByRole("button", { name: s.revoke.confirm }).click();
        await expect(rows).toHaveCount(machines.length - 1);
        expect(backend.callsTo("DELETE /api/v2/machines/{id}").map((c) => c.params.id)).toEqual(["m-old-vm"]);

        // 改收什么：写得不对的说是哪一条，存好以后给一条不带令牌的命令
        const UPDATE = "PUT /api/v2/machines/{id}";
        backend.on(UPDATE, () => new Failure(400, { error: "x", code: "invalid_params", field: "collect", problem: "file_path", params: { path: "a.log" } }));
        await openMenu(page, t, "backup-01");
        await page.getByRole("button", { name: s.collect.menu, exact: true }).click();
        await dialog.locator("textarea").fill("a.log");
        await dialog.getByRole("button", { name: s.collect.save, exact: true }).click();
        await expect(dialog).toContainText(fill(s.collect.problems.file_path, { path: "a.log" }));
        await expect(page.locator("[data-sonner-toast]")).toHaveCount(0, { timeout: 8_000 }); // 上一步的提示还盖着一块
        expect(await layoutOf(page)).toEqual(CLEAN);
        consoleErrors.length = 0;
        backend.on(UPDATE, () => undefined as never);
        await dialog.locator("textarea").fill("/var/log/a.log");
        await dialog.getByRole("button", { name: s.collect.save, exact: true }).click();
        await expect(dialog).toContainText(fill(s.collect.addedFiles, { name: "backup-01" })); // 多读一个文件，要在那台机器上再跑一次命令
        await expect(command(page)).toHaveCount(1);
        await expect(command(page)).toContainText("--update");
        expect(backend.callsTo(UPDATE).at(-1)?.body).toEqual({ collect: { logs: "warning", docker: true, apps: false, programs: true, files: ["/var/log/a.log"] } });
        expect(await layoutOf(page)).toEqual(CLEAN);
        await dialog.locator("footer").getByRole("button", { name: t.ui.common.close }).click();

        await openMenu(page, t, "backup-01");
        await page.getByRole("button", { name: s.menu.markOff, exact: true }).click();
        await expect(page.getByText(fill(s.marked.on, { name: "backup-01" }))).toBeVisible();
        expect(backend.callsTo("PUT /api/v2/machines/{id}").at(-1)).toMatchObject({ params: { id: "m-backup-01" }, body: { sometimesOff: true } });
      });

      test("脚本：失败的写退出码、没按时跑的写晚了多久；系统自带的收起来；能让一个不提醒", async ({ page, app, backend, t }) => {
        const s = t.ui.machines.scripts;
        await app.open(paths.machine("report-vm"));
        const card = page.locator("#scripts");
        const row = (name: string) => card.getByRole("row").filter({ hasText: name });
        await expect(row("nightly-report")).toContainText(fill(s.failedCode, { code: 1 }));
        await expect(row("sync-orders")).toContainText(fill(s.asUser, { user: "app" }));
        await expect(row("sync-orders")).toContainText(/1 *(小时|時間|h) *40/);
        await expect(row("cleanup-tmp")).toContainText(s.judging.few_runs);
        await expect(row("cleanup-tmp")).toContainText(s.quiet);
        await expect(row("fwupd-refresh")).toContainText(s.builtinTag);
        await expect(row("logrotate")).toBeHidden();
        await expect(card).toContainText(RUN_PREFIX);
        expect(await layoutOf(page)).toEqual(CLEAN);
        await card.locator("summary").click();
        await expect(row("logrotate")).toBeVisible();
        expect(await layoutOf(page)).toEqual(CLEAN);

        const QUIET = "PUT /api/v2/machines/{id}/items/quiet";
        backend.on(QUIET, () => undefined as never);
        await page.getByRole("button", { name: fill(s.menu, { name: "sync-orders" }), exact: true }).click();
        await page.getByRole("button", { name: s.turnQuiet, exact: true }).click();
        await expect(page.getByText(fill(s.nowQuiet, { name: "sync-orders" }))).toBeVisible();
        expect(backend.callsTo(QUIET).at(-1)).toMatchObject({ params: { id: "m-report-vm" }, body: { kind: "cron", name: "sync-orders", user: "app", quiet: true } });
      });

      test("容器与最近的错误日志：停了的在前，停着却不提醒的写为什么；能让一个不提醒；日志展开看得到从哪来", async ({ page, app, backend, t }) => {
        const s = t.ui.machines;
        await app.open(paths.machine(WITH_DOCKER));
        await expect(page.locator(".ai-line")).toContainText(fill(s.page.attention.stopped, { name: "shop-worker-with-a-rather-long-name-1" }));
        const card = page.locator("#containers");
        const row = (name: string) => card.getByRole("row").filter({ hasText: name });
        await expect(card.locator(".tr:not(.th)").first()).toContainText("shop-worker");
        await expect(row("shop-web-1")).toContainText("3.1%");
        await expect(row("redis")).toContainText(s.containers.quiet);
        await expect(row("shop-migrate-1")).toContainText(s.containers.why.short);
        const logs = page.locator("#logs");
        await expect(logs.locator(".logrow")).toHaveCount(4);
        await logs.locator(".logrow").nth(2).click();
        await expect(logs.locator(".logdetail")).toContainText(s.logs.sources.container);
        await expect(logs.locator(".logdetail")).toContainText("order=10023");
        expect(await layoutOf(page)).toEqual(CLEAN);

        const QUIET = "PUT /api/v2/machines/{id}/items/quiet";
        backend.on(QUIET, () => undefined as never);
        await page.getByRole("button", { name: fill(s.containers.menu, { name: "redis" }), exact: true }).click();
        await page.getByRole("button", { name: s.containers.turnLoud, exact: true }).click();
        await expect(page.getByText(fill(s.containers.nowLoud, { name: "redis" }))).toBeVisible();
        expect(backend.callsTo(QUIET).at(-1)).toMatchObject({ params: { id: `m-${WITH_DOCKER}` }, body: { kind: "container", name: "redis", quiet: false } });
      });

      test("上面的应用：服务点得进去，闲着的不写成 0；往哪里送、丢了多少；没有选的旁边直接能改", async ({ page, app, t }) => {
        const s = t.ui.machines.apps;
        await app.open(paths.machine(WITH_DOCKER));
        const card = page.locator("#apps");
        const row = (name: string) => card.locator(".tr").filter({ hasText: name });
        await expect(row("ledger")).toContainText("2.1%");
        await expect(row("ledger")).toContainText(fill(s.alsoOn, { machines: "backup-01" }));
        await expect(row("stock-sync")).not.toContainText("0%");
        await expect(card.getByRole("link", { name: /ledger/ }).first()).toHaveAttribute("href", /services\/_outside\.shop\/ledger/);
        await expect(card).toContainText("5,120");
        await card.getByText(s.how.title, { exact: true }).click();
        await expect(card.locator("code.token").first()).toContainText("http://127.0.0.1:4318");
        await expect(card.locator("code.token").nth(2)).toContainText("host.docker.internal:host-gateway");
        expect(await layoutOf(page)).toEqual(CLEAN);

        await app.open(paths.machine("backup-01"));
        await expect(card).toContainText(s.off);
        await card.getByRole("button", { name: t.ui.machines.collect.menu, exact: true }).click();
        await expect(page.locator(".modal")).toContainText(t.ui.machines.collect.apps);
        expect(await layoutOf(page)).toEqual(CLEAN);
      });

      test("容器点开看它自己的日志：地址里带着、能去掉、能后退；一条都没有时说清为什么；定时器也一样", async ({ page, app, backend, t }) => {
        const s = t.ui.machines.logs;
        const LOGS = "POST /api/v2/machines/{id}/logs/query";
        await app.open(paths.machine(WITH_DOCKER));
        backend.on(LOGS, () => machineLogs({ total: 0, logs: [], origins: [], points: [], nextOffset: null }));
        await page.locator("#containers").getByRole("link", { name: "redis", exact: true }).click();
        await expect(page).toHaveURL(/source=container&origin=redis/);
        await expect.poll(() => backend.callsTo(LOGS).at(-1)?.body).toMatchObject({ source: "container", origin: "redis" });
        await expect(page.getByText(s.none.quiet)).toBeVisible();
        expect(await layoutOf(page)).toEqual(CLEAN);
        await page.locator(".qbar .chips").getByRole("button", { name: /redis/ }).click();
        await expect(page).not.toHaveURL(/origin=/);
        await page.goBack();
        await expect(page).toHaveURL(/origin=redis/);

        await app.open(paths.machine("report-vm"));
        await expect(page.locator("#scripts").getByRole("link", { name: "tidy", exact: true })).toHaveAttribute("href", /source=journal&origin=tidy\.service/);
        await expect(page.locator("#scripts").getByRole("link", { name: "db-backup", exact: true })).toHaveCount(0);
      });

      test("日志页按机器看：换到一台机器，按来源、级别筛，往前翻时停在同一段时间；没有存下来的写明", async ({ page, app, backend, t }) => {
        const s = t.ui.machines.logs;
        const LOGS = "POST /api/v2/machines/{id}/logs/query";
        await app.open(paths.logs());
        await page.getByLabel(s.of.label).selectOption("report-vm");
        await expect(page.locator(".logrow")).toHaveCount(4);
        await expect(page).toHaveURL(/machine=report-vm/);
        await expect(page.getByText(/48,210/)).toBeVisible();
        expect(await layoutOf(page)).toEqual(CLEAN);
        expect(backend.callsTo(LOGS).at(-1)).toMatchObject({ params: { id: "m-report-vm" } });
        await page.getByRole("button", { name: t.ui.logs.list.more, exact: true }).click();
        await expect(page.locator(".logrow")).toHaveCount(5);
        expect(backend.callsTo(LOGS).at(-1)?.body).toMatchObject({ offset: 50, startTime: expect.any(String), endTime: NOW });
        expect(backend.callsTo(LOGS).at(-1)?.body).not.toHaveProperty("since");

        await page.locator(".facets").getByRole("button", { name: /nightly-report\.service/ }).click();
        await expect.poll(() => backend.callsTo(LOGS).at(-1)?.body).toMatchObject({ source: "journal", origin: "nightly-report.service" });
        await page.locator(".facets").getByRole("button", { name: new RegExp(`^${t.ui.logs.levels.error}`) }).click();
        await expect.poll(() => backend.callsTo(LOGS).at(-1)?.body).toMatchObject({ level: "error", origin: "nightly-report.service" });
        expect(await layoutOf(page)).toEqual(CLEAN);
        await page.getByLabel(s.of.label).selectOption("");
        await expect(page).not.toHaveURL(/machine=/);
      });
    });
  }
}

test("表里：没有声音的写多久了、不写 CPU 与内存；平时会关机的不当成出事；还没装上的照实说", async ({ page, app, t }) => {
  const s = t.ui.machines;
  await app.open(paths.infra());
  const row = (name: string) => table(page, t.ui.infra.nodes.title).getByRole("link").filter({ hasText: name });
  await expect(row(SILENT)).toContainText(fill(s.state.silent, { span: "18 分钟" }));
  await expect(row(SILENT)).toContainText("72%");
  await expect(row(SILENT).getByText(s.noReading, { exact: true })).toHaveCount(4); // CPU、内存、温度、上面跑着什么
  await expect(row("report-vm")).toContainText(`${fill(s.scripts.failed, { n: 1 })}、${fill(s.scripts.late, { n: 1 })}`);
  await expect(row("backup-01")).toContainText(fill(t.ui.infra.nodes.scripts, { n: 4 }));
  await expect(row(WITH_DOCKER)).toContainText(fill(s.containers.stopped, { n: 1 }));
  await expect(row("dev-desktop")).toContainText(s.state.off);
  await expect(row("old-vm")).toContainText(s.state.waiting);
});

test("硬件要注意的：表里那一行与机器自己的情况里都写", async ({ page, app, t }) => {
  const h = t.ui.infra.hardware;
  await app.open(paths.infra());
  await expect(table(page, t.ui.infra.nodes.title).getByRole("link").filter({ hasText: "report-vm" })).toContainText(h.parts.disk_await);
  await app.open(paths.machine("report-vm"));
  await expect(page.locator("dl.kv")).toContainText(h.parts.disk_await);
});

test("详情：没有声音时说清楚，没有封锁这一类节点的操作；几次没有声音列得出来", async ({ page, app, t }) => {
  const s = t.ui.machines;
  await app.open(paths.machine(SILENT));
  await expect(page.locator(".ai-line")).toContainText(fill(s.page.lastDisk, { pct: 72 }));
  await expect(table(page, s.page.silencesTitle)).toContainText(s.page.ongoing);
  await expect(table(page, s.page.silencesTitle)).toContainText("23 分钟");
  await expect(page.getByText(/封锁|排空|驱逐/)).toHaveCount(0);
  // 要多给权限的：给出命令；读不了的写清是哪一样
  await expect(page.getByText(fill(s.collect.permission, { name: SILENT }))).toBeVisible();
  await expect(page.locator("code.token").filter({ hasText: "--update" })).toBeVisible();
  await app.open(paths.machine("report-vm"));
  await expect(page.getByText(s.collect.unread.docker.missing)).toBeVisible();
  await expect(page.getByText(fill(s.collect.unread.file.denied, { path: "/srv/report/run.log" }))).toBeVisible();
  await expect(page.getByText(/48,210/)).toBeVisible(); // 日志写得太多、没存下来的
  await app.open(paths.machine("nobody"));
  await expect(page.getByText(fill(s.page.notFound, { name: "nobody" }))).toBeVisible();
});

test("改收什么：装着现在的程序的自己换上，不给命令；早先那种装法的给一条命令，换过来的好处也说清", async ({ page, app, backend, t }) => {
  const s = t.ui.machines.collect;
  const NAME = "backup-01";
  await addProbe(page);
  const command = page.locator("code.token").filter({ hasText: "--update" });
  const show = async (over: Parameters<typeof machine>[1]) => {
    const one = machine(NAME, over);
    backend.on(LIST, () => machineList([one]));
    backend.on(ONE, () => machineDetail(one));
    await app.open(paths.machine(NAME));
  };
  const change = async () => {
    await page.getByRole("button", { name: s.menu }).first().click();
    await page.getByRole("dialog").getByRole("button", { name: s.save }).click();
  };
  backend.on("PUT /api/v2/machines/{id}", () => undefined);

  await show({});
  await change();
  await expect(page.getByRole("dialog").getByText(fill(s.switching, { name: NAME }))).toBeVisible();
  await expect(command).toHaveCount(0);

  await show({ outdated: true, collect: { logs: "warning", docker: true, files: ["/srv/new.log", "/srv/a.log"], apps: false, programs: true }, reads: [{ what: "file", path: "/srv/new.log", state: "not_allowed" }, { what: "file", path: "/srv/a.log", state: "ok" }] });
  await expect(page.getByText(fill(s.permission, { name: NAME }))).toBeVisible();
  await expect(page.getByText(fill(s.unread.file.not_allowed, { path: "/srv/new.log" }))).toBeVisible();
  await expect(command).toHaveCount(1);
  await expect(command).toHaveText(updateCommand(new URL(page.url()).origin));

  // 装着的程序核对得了安装脚本：给它自己的那条，不再下载脚本
  const checked = "sudo /opt/atlhyper-machine/bin/atlhyper-agent update";
  await show({ outdated: true, rerunCommand: checked });
  await expect(page.locator("code.token").filter({ hasText: "atlhyper-agent" })).toHaveText(checked);
  await expect(command).toHaveCount(0);

  await show({ switching: true });
  await expect(page.getByText(fill(s.switchingLine, { name: NAME }))).toBeVisible();
  await expect(command).toHaveCount(0);

  await show({ officialPrograms: true, followsChanges: false });
  await expect(page.getByText(fill(s.officialPrograms, { name: NAME }))).toBeVisible();
  await expect(command).toHaveText(updateCommand(new URL(page.url()).origin));
  expect(await layoutOf(page)).toEqual(CLEAN);
  await change();
  await expect(page.getByRole("dialog").getByText(fill(s.rerun, { name: NAME }))).toBeVisible();

  await show({ officialPrograms: true, followsChanges: false, outdated: true });
  await expect(page.getByText(fill(s.outdatedLine, { name: NAME }))).toBeVisible();
  await expect(page.getByText(fill(s.officialPrograms, { name: NAME }))).toHaveCount(0);
});

test("上面的 Agent：是哪一版、有没有新的；更新一台、更新全部、自动更新；没有换成的说为什么", async ({ page, app, backend, t }) => {
  const p = t.ui.machines.program;
  const old = (over: object = {}) => ({ version: "dev-1111111", state: "web" as const, why: "" as const, canUpdate: true, update: null, ...over });
  const attempt = (phase: "replacing" | "failed", reason: "" | "not_reaching") => ({ version: "dev-2b7c1d0", from: "dev-1111111", phase, reason, by: "Admin", auto: false, askedAt: ago(5 * MINUTE), phaseAt: ago(4 * MINUTE) });
  let rows = [machine("backup-01", { program: old() }), machine("report-vm", { program: old({ canUpdate: false, update: attempt("failed", "not_reaching") }) }), machine("build-box"), machine("edge-vm", { program: old({ state: "by_command", why: "turned_off", canUpdate: false }) })];
  const asked: string[] = [];
  let auto = false;
  backend.on(LIST, () => machineList(rows, { updates: { ...machineList(rows).updates, auto, stoppedBy: ["report-vm"] } }));
  backend.on(ONE, ({ params }) => {
    const one = machineDetail(rows.find((m) => m.id === params.id) ?? rows[0]);
    if (params.id === "m-report-vm" && one.node) delete one.node.agentMemoryBytes; // 旧版的 Agent 没有报
    return one;
  });
  backend.on("POST /api/v2/machines/{id}/program/update", ({ params }) => {
    asked.push(params.id);
    rows = rows.map((m) => (m.id === params.id ? { ...m, program: old({ canUpdate: false, update: attempt("replacing", "") }) } : m));
    return undefined;
  });
  backend.on("POST /api/v2/machines/programs/update", () => {
    asked.push("all");
    return { queued: 1 };
  });
  backend.on("PUT /api/v2/machines/programs/auto-update", ({ body }) => {
    auto = body.enabled;
    return undefined;
  });
  await addProbe(page);
  await app.open(paths.settings("clusters"));
  const card = page.locator(".card").filter({ has: table(page, t.ui.machines.settings.title) });
  const row = (name: string) => table(page, t.ui.machines.settings.title).getByRole("row").filter({ hasText: name });
  await expect(card).toContainText("dev-2b7c1d0");
  await expect(row("build-box")).toContainText(p.state.current);
  await expect(row("report-vm")).toContainText(fill(p.phase.failed, { version: "dev-2b7c1d0", from: "dev-1111111" }));
  await expect(card).toContainText(fill(p.stopped, { names: "report-vm" }));
  expect(await layoutOf(page)).toEqual(CLEAN);
  await card.getByRole("switch", { name: p.auto }).click();
  await expect(card.getByRole("switch", { name: p.auto })).toHaveAttribute("aria-checked", "true");
  await card.getByRole("button", { name: fill(p.updateAll, { n: 1 }) }).click();
  await page.getByRole("dialog").getByRole("button", { name: p.all.confirm }).click();
  await expect.poll(() => asked).toEqual(["all"]);

  await app.open(paths.machine("backup-01"));
  await expect(page.locator("main")).toContainText(fill(p.memory, { size: "62 MiB" }));
  await page.getByRole("button", { name: p.update, exact: true }).click();
  await expect(page.getByRole("dialog")).toContainText(p.body);
  await page.getByRole("dialog").getByRole("button", { name: p.one.confirm }).click();
  await expect.poll(() => asked).toEqual(["all", "m-backup-01"]);
  await expect(page.locator("main")).toContainText(fill(p.phase.replacing, { version: "dev-2b7c1d0" }));

  await app.open(paths.machine("report-vm"));
  await expect(page.locator("main")).toContainText(p.reason.not_reaching);
  await expect(page.locator("main")).not.toContainText(new RegExp(p.memory.replace("{size}", "\\d\\S* \\S*B"))); // 没有报的不写，不是 0
  await app.open(paths.machine("edge-vm"));
  await expect(page.locator("main")).toContainText(fill(p.why.turned_off, { name: "edge-vm", version: "dev-2b7c1d0" }));
  await expect(page.locator("main")).toContainText("--update");
});

test("最早那一版装的：说清要再跑一次命令才看得到脚本，命令给出来", async ({ page, app, backend, t }) => {
  const old = machine("backup-01", { oldInstall: true, outdated: true, scripts: { own: 0, failed: 0, late: 0 } });
  backend.on(LIST, () => machineList([old]));
  backend.on(ONE, () => ({ ...machineDetail(old), scripts: [] }));
  await app.open(paths.machine("backup-01"));
  await expect(page.getByText(fill(t.ui.machines.collect.oldInstall, { name: "backup-01" }))).toBeVisible();
  await expect(page.locator("code.token").filter({ hasText: "--update" })).toBeVisible();
  await expect(page.locator("#scripts")).toContainText(t.ui.machines.scripts.oldInstall);
});

for (const width of [1440, 400]) {
  test(`名字都是用户起的：很长的、带点和横线的，${width} 宽下不撑破`, async ({ page, app, backend, t }) => {
    await page.setViewportSize({ width, height: 1000 });
    await addProbe(page);
    const name = `${"reporting-and-reconciliation.".repeat(2)}x9000`;
    const long = machine(name, { outdated: true, docker: "ok", containers: { running: 1, stopped: 0, alerting: 0 }, collect: { logs: "all", docker: true, files: [], apps: true, programs: true } });
    const detail = machineDetail(long);
    backend.on(LIST, () => machineList([long]));
    const given = infraData[ROWS];
    backend.on(ROWS, () => ({ ...given, rows: [{ ...given.rows.find((r) => r.name === "report-vm")!, name }] }));
    backend.on(ONE, () => ({
      ...detail,
      scripts: [{ ...detail.scripts[0], name: "sync_orders:from/warehouse@2026-with-a-very-long-name-without-any-space" }],
      apps: { ...detail.apps, receiver: { httpPort: 14318, grpcPort: 14317, dockerAddress: "172.17.0.1" }, services: [{ name: "orders.reconciliation-service-with-a-very-long-name-9000", namespace: "_outside.warehouse-and-logistics-department", environment: "production-eu-central", traced: true, rps: 1, errorPct: 0, p95Ms: 12, lastSeenAt: ago(9), alsoOn: [] }] },
    }));
    for (const path of [paths.infra(), paths.machine(name)]) {
      await app.open(path);
      await expect(page.getByText(name).first()).toBeVisible();
      expect(await layoutOf(page), path).toEqual(CLEAN);
    }
    await page.locator("#apps").getByText(t.ui.machines.apps.how.title, { exact: true }).click();
    expect(await layoutOf(page)).toEqual(CLEAN);
  });
}

test("配置里写着对外地址的，命令用它", async ({ page, app, backend, t }) => {
  const s = t.ui.machines;
  backend.on(LIST, machineList([], { publicUrl: "https://atlhyper.example.com" }));
  const added = machine("backup-02", { state: "waiting", lastSeenAt: null });
  backend.on(ADD, { machine: added, token: MACHINE_TOKEN });
  backend.on(ONE, machineDetail(added));
  await app.open(paths.infra());
  await expect(page.getByText(s.empty)).toBeVisible();
  await page.getByRole("button", { name: s.add }).click();
  await page.locator(".modal input.mono").fill("backup-02");
  await page.keyboard.press("Enter");
  await expect(command(page)).toHaveText(installCommand("https://atlhyper.example.com", MACHINE_TOKEN));
  await expect(page.locator(".modal")).toContainText(s.install.addressSet);
});

test("Station 接不了时写明原因", async ({ page, app, backend, t }) => {
  for (const intake of ["station_offline", "station_outdated", "no_telemetry"] as const) {
    backend.on(LIST, machineList([], { intake }));
    await app.open(paths.infra());
    await expect(page.getByText(t.ui.machines.intake[intake])).toBeVisible();
  }
});

for (const viewer of ["guest", "viewer", "operator"] as const) {
  test.describe(viewer, () => {
    test.use({ viewer });
    test("看得到机器，加不了、管不了", async ({ page, app, t }) => {
      const s = t.ui.machines;
      await app.open(paths.infra());
      await expect(table(page, t.ui.infra.nodes.title)).toContainText("backup-01");
      await expect(page.getByRole("button", { name: s.add })).toHaveCount(0);
      await app.open(paths.machine("backup-01"));
      await expect(page.getByRole("button", { name: fill(s.menu.open, { name: "backup-01" }) })).toHaveCount(0);
    });
  });
}

test("是 Mac 的：收不了的与没有的各收成一行，不当成读不了；改收什么里只剩收得了的", async ({ page, app, backend, t }) => {
  const NAME = "mini";
  const lacks = { why: "mac" as const, collect: ["scripts" as const, "logs" as const, "docker" as const, "apps" as const], measures: ["memPressure" as const, "diskBusy" as const] };
  const one = machine(NAME, { os: "macOS 26.6.2", model: "Mac mini (2024)", lacks, docker: "off", reads: [{ what: "timers", path: "", state: "unsupported" }, { what: "logs", path: "", state: "unsupported" }] });
  backend.on(LIST, () => machineList([one]));
  backend.on(ONE, () => ({ ...machineDetail(one), scripts: [], containers: [] }));
  await app.open(paths.machine(NAME));
  const mac = t.ui.machines.collect.mac;
  await expect(page.locator(".fold-list")).toContainText(mac.collectTitle);
  await expect(page.locator(".fold-list")).toContainText("脚本、系统日志、Docker 容器、应用的链路");
  await expect(page.locator(".fold-list")).toContainText("内存压力、磁盘忙着的时间");
  await expect(page.locator(".note-card")).toHaveCount(0);
  await expect(page.getByText("Mac mini (2024)")).toBeVisible();
  await page.getByRole("button", { name: t.ui.machines.collect.menu }).first().click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByText(mac.filesHint)).toBeVisible();
  await expect(dialog.getByRole("checkbox")).toHaveCount(1);
  await expect(dialog.getByRole("checkbox", { name: t.ui.machines.collect.programs })).toBeVisible();
  await expect(dialog.getByRole("textbox")).toHaveCount(1);
});
