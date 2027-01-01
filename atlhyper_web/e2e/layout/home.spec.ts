/** 总览的先后：现在有没有事、提问框在最上面；没有事的块不出现；应用与机器各一张表 */
import { paths } from "@/lib/paths";
import { calmBrief } from "../data/insights";
import { changesData, checkoutRelease, isRoutine, single } from "../data/changes";
import { fill } from "@/lib/format/template";
import { manyApps } from "../data/identity";
import { homeApps, homeAppsTrouble, overviewData } from "../data/overview";
import { expect, test } from "../support/test";

test("五种说法分开：读不到、失联、监控断了时页面上没有「没有出事」", async ({ page: p, app, backend, t }) => {
  const at = calmBrief.generatedAt;
  const said = t.ui.insight.codes["brief.calm"];
  const states = [
    ["all_clear", "brief.calm", "ok"],
    ["learning", "brief.calm_learning", "ok"],
    ["unknown", "brief.incidents_unknown", "warn"],
    ["lost", "brief.lost", "warn"],
    ["blind", "brief.blind", "warn"],
  ] as const;
  for (const [pill, code, tone] of states) {
    backend.on("GET /api/v2/overview/brief", { ...calmBrief, pill, tone, title: { code, params: { at } }, body: [] });
    await app.open(paths.home());
    await expect(p.locator(".g-calm h1")).toContainText(t.ui.insight.codes[code].split("{at}")[0].trim());
    await expect(p.getByText(said), pill).toHaveCount(pill === "all_clear" ? 1 : 0);
  }
});

test("先答案：没有事时，一句话、三个数、提问框在第一屏的最上面；1440 与手机宽都不横着滚", async ({ page: p, app, backend }) => {
  backend.on("GET /api/v2/overview/brief", calmBrief);
  await app.open(paths.home());
  await expect(p.locator(".g-nums dt")).toHaveCount(3);
  await expect(p.locator(".chart")).toHaveCount(0); // 平时没有用的图不在首页
  for (const width of [1440, 390]) {
    await p.setViewportSize({ width, height: 900 });
    await expect.poll(() => p.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
    const box = (await p.locator(".hero-ask input").boundingBox())!;
    expect(box.y + box.height, `${width}：提问框`).toBeLessThan(560);
    const first = (await p.locator("main .card").nth(1).boundingBox())!;
    expect(box.y).toBeLessThan(first.y);
  }
});

test("提问：框与现成的问题带着问题去提问页；没有给对话分配模型、没有权限时只写一句，不留用不了的框", async ({ page: p, app, backend, t }) => {
  backend.on("GET /api/v2/overview/brief", calmBrief);
  await app.open(paths.home());
  const ask = p.locator(".hero-ask");
  await ask.getByRole("textbox").fill("shop 为什么慢");
  await ask.getByRole("textbox").press("Enter");
  await expect(p.getByRole("textbox")).toHaveValue("shop 为什么慢");

  backend.on("GET /api/v2/ai/conversations", { conversations: [], retentionDays: 30, chatReady: false });
  await app.open(paths.home());
  await expect(ask).toContainText(t.ui.ask.notReady);
  await expect(ask.getByRole("textbox")).toHaveCount(0);
});

test("应用：正式的在前，写得出几个服务、只算从外面进来的请求；点进去是依赖图的那个环境，只有一个服务的直接进它", async ({ page: p, app, backend, t }) => {
  backend.on("GET /api/v2/observe/services/directory", manyApps["GET /api/v2/observe/services/directory"]);
  backend.on("GET /api/v2/overview/apps", homeApps);
  backend.on("GET /api/v2/overview/brief", calmBrief);
  await app.open(paths.home());
  const rows = p.getByRole("table", { name: t.ui.home.apps.title }).getByRole("link");
  await expect(rows).toHaveCount(homeApps.apps.length);
  const dev = rows.filter({ hasText: "shop" }).filter({ hasText: t.ui.identity.groups.dev });
  await expect(dev).toHaveAttribute("href", paths.serviceMap("dev"));
  await expect(dev).toContainText("3.4");
  await expect(dev.locator(".tile")).toHaveCount(7);
  // 服务多时图标后面的个数跟在同一行
  const many = rows.filter({ hasText: "mall" });
  await expect(many).toContainText("+18");
  const [tile, count] = [(await many.locator(".tile").first().boundingBox())!, (await many.locator(".home-tiles small").boundingBox())!];
  expect(count.y + count.height).toBeLessThanOrEqual(tile.y + tile.height + 2);
  expect(await many.locator(".home-tiles").evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0);
  await expect(rows.filter({ hasText: "petstore" })).toHaveAttribute("href", paths.service("samples", "petstore", undefined, "dev"));

  // 手机上不用横着滚就看得到好不好
  await p.setViewportSize({ width: 390, height: 844 });
  const table = p.getByRole("table", { name: t.ui.home.apps.title });
  const status = (await dev.getByText(t.ui.home.apps.fine).boundingBox())!;
  expect(status.x + status.width).toBeLessThanOrEqual(390);
  expect(await table.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0);
  await p.setViewportSize({ width: 1440, height: 900 });

  backend.on("GET /api/v2/overview/apps", homeAppsTrouble);
  await app.open(paths.home());
  await expect(rows.first()).toContainText(t.ui.identity.groups.dev); // 有问题的最前，不管是哪个环境
  await expect(rows.first()).toContainText(t.ui.home.apps.troubled.replace("{n}", "2"));
});

test("机器：节点与外面的机器一张表；吃紧的那一样标黄，没有读数的不写 0，关着的写从什么时候起；节点没取到时说没取到", async ({ page: p, app, backend, t }) => {
  const h = t.ui.home.machines;
  backend.on("GET /api/v2/overview/brief", calmBrief);
  await app.open(paths.home());
  const rows = p.getByRole("table", { name: h.title }).getByRole("link");
  await expect(rows.first()).toContainText("node-2");
  await expect(rows.first().locator(".meter.warn")).toHaveCount(1);
  await expect(rows.filter({ hasText: "edge-1" })).toHaveAttribute("href", paths.machine("edge-1"));
  await expect(rows.filter({ hasText: "edge-1" })).toContainText(h.outside);
  await expect(rows.filter({ hasText: "node-3" })).toContainText(t.ui.infra.nodes.notYet); // 刚接上：CPU 还算不出，不写 0%
  await expect(rows.filter({ hasText: "laptop" })).toContainText("—");
  await expect(rows.filter({ hasText: "laptop" })).toContainText(h.off.replace("{at}", "").trim());

  backend.on("GET /api/v2/overview/machines", { machines: overviewData["GET /api/v2/overview/machines"].machines.filter((x) => x.outside), nodesMissing: true });
  await app.open(paths.home());
  await expect(p.getByText(h.nodesMissing)).toBeVisible();
  await expect(rows).toHaveCount(2);
});

test("值得看一眼：写出是哪几个对象、怎么了，点得过去；没有时整块不出现，没取到、数据断了各写各的", async ({ page: p, app, backend, t }) => {
  const h = t.ui.home.watch;
  const signal = (name: string) => ({ code: "watch.anomaly" as const, params: { signal: name } });
  const at = (watch: Partial<typeof calmBrief.calm.watch>) => ({ ...calmBrief, calm: { ...calmBrief.calm, watch: { ...calmBrief.calm.watch, ...watch } } });
  const items: typeof calmBrief.calm.watch.items = [
    { type: "service", namespace: "shop", name: "checkout", host: "", notes: [signal("apm_latency")] },
    { type: "ingress", namespace: "shop", name: "web-80", host: "shop.example.com", notes: [signal("apm_errors"), { code: "watch.slo_below" as const, params: { availability: 95.6, target: 99, span: 7 * 86400 } }] },
    { type: "node", namespace: "", name: "node-2", host: "", notes: [{ code: "watch.node_usage" as const, params: { nodeMetric: "psi_io", nowPct: 35, usualPct: 2 } }] },
  ];
  const card = p.locator(".g-watch");
  backend.on("GET /api/v2/overview/brief", at({ items, more: 2 }));
  await app.open(paths.home());
  await expect(card).toContainText("链路延迟升高，还没到报警的程度");
  await expect(card).toContainText("可用 95.6%，目标 99%");
  await expect(card).toContainText("有任务在等磁盘的时间占 35%，平时 2% 左右，还没到报警的程度");
  await expect(card).toContainText("另外还有 2 件");
  const hrefs = await card.locator("a").evaluateAll((links) => links.map((a) => a.getAttribute("href")));
  expect(hrefs).toEqual([paths.service("shop", "checkout"), paths.slo("shop.example.com"), paths.node("node-2")]);

  // 内存一直贴着上限的容器：工作负载能点到它的资源页，写得出哪个容器、多久了、上限多少、还差多少
  const memory = { container: "app", usedPct: 97, forSeconds: 17 * 3600, limitBytes: 2 ** 30, leftBytes: 31 * 2 ** 20 };
  backend.on("GET /api/v2/overview/brief", at({ items: [{ type: "deployment", namespace: "shop", name: "orders", host: "", notes: [{ code: "watch.memory_near" as const, params: memory }, { code: "watch.memory_near_more" as const, params: { count: 4 } }] }] }));
  await app.open(paths.home());
  await expect(card).toContainText("容器 app 的内存一直在上限的 97% 左右，已经 17 小时以上：上限 1 GiB，还差 31 MiB，没有再涨");
  await expect(card).toContainText("一共 4 个");
  await expect(card.getByRole("link", { name: "shop/orders" })).toHaveAttribute("href", paths.resources("deployment", { namespace: "shop", name: "orders" }));

  // 一件都没有：整块不出现，不留空框
  backend.on("GET /api/v2/overview/brief", at({}));
  await app.open(paths.home());
  await expect(p.getByRole("table", { name: t.ui.home.apps.title })).toBeVisible();
  await expect(card).toHaveCount(0);

  backend.on("GET /api/v2/overview/brief", at({ missing: ["risk"] }));
  await app.open(paths.home());
  await expect(card).toContainText("异常信号没取到");
  await expect(card.getByRole("button", { name: t.ui.common.retry })).toBeVisible();

  backend.on("GET /api/v2/overview/brief", at({ items, outdated: true }));
  await app.open(paths.home());
  await expect(card.getByText(h.outdated)).toBeVisible();
});

test("最近的变更：只换了 sidecar 的那一条只写从哪版到哪版、是哪个容器，不写镜像地址；对象的名字写得全", async ({ page: p, app, backend, t }) => {
  const c = t.ui.resources.change;
  const all = changesData["GET /api/v2/changes"];
  const ref = (tag: string) => `registry.example.com/example-org/monitoring-station:dev-${tag}`;
  const station = { ...single(checkoutRelease), items: [{ ...checkoutRelease, after: undefined, version: undefined, sidecarVersion: { container: "station", from: "2d63177", to: "cd2e042" },
    entity: { key: "monitoring-dev/deployment/monitoring-station", kind: "deployment" as const, namespace: "monitoring-dev", name: "monitoring-station" }, detail: { images: [{ container: "station", from: ref("2d63177"), to: ref("cd2e042") }], sidecars: ["station"] } }], after: undefined };
  backend.on("GET /api/v2/changes", { ...all, rows: [station], days: undefined });
  await app.open(paths.home());
  const line = p.locator(".chg-ln").first();
  await expect(line).toContainText(fill(c.rolloutVersion, { from: "2d63177", to: "cd2e042" }));
  await expect(line).toContainText(fill(c.rolloutSidecar, { container: "station" }));
  await expect(line).not.toContainText("registry.example.com");
  const cut = await line.locator("b > span").evaluateAll((all) => all.filter((x) => x.scrollWidth > x.clientWidth + 1).length);
  expect(cut, "命名空间与名字都没有被截掉").toBe(0);
});

test("最近的变更：不列作业跑成、自动伸缩这类平常事；只有它们时写一句带链接，不留空框", async ({ page: p, app, backend, t }) => {
  const h = t.ui.home.changes;
  const all = changesData["GET /api/v2/changes"];
  const seen = all.rows.filter((r) => !isRoutine(r));
  expect(seen.length).toBeLessThan(all.rows.length);
  // 像后端那样：要了才不列，条数照样算上
  const reply = (rows: typeof seen) => (r: { query: URLSearchParams }) => ({ ...all, rows: r.query.get("without_routine") === "true" ? rows : all.rows, days: undefined });
  backend.on("GET /api/v2/changes", reply(seen));
  await app.open(paths.home());
  const card = p.locator("section.card").filter({ has: p.getByRole("heading", { name: h.title }) });
  await expect(card.locator(".chg")).toHaveCount(seen.length);

  backend.on("GET /api/v2/changes", reply([]));
  await app.open(paths.home());
  await expect(card.locator(".chg")).toHaveCount(0);
  const line = card.getByRole("link");
  await expect(line).toHaveCount(1);
  await expect(line).toHaveText(new RegExp(`${all.total} 条`));
  await line.click();
  await expect(p).toHaveURL(new RegExp(`${paths.changes()}$`));
});
