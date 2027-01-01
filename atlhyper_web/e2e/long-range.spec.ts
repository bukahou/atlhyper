/** 90 天、1 年：只在看得了更早的页出现，别的页落回 7 天；节点、机器、服务的图由主控存着的历史画 */
import { paths } from "@/lib/paths";
import { customRangeValue } from "@/ui/hooks/useUiRange";
import { checkoutDetail } from "./data/services";
import { ago, DAY, NOW } from "./data/time";
import { chooseRange } from "./pages";
import { expect, test } from "./support/test";

const daysBetween = (q: Record<string, string>) => (Date.parse(q.end) - Date.parse(q.start)) / DAY / 1000;
const custom = (fromDays: number, toDays: number) => customRangeValue(ago(fromDays * DAY), ago(toDays * DAY), Date.parse(NOW));

test("节点页选 90 天，到日志落回 7 天并写明，到服务页还是 90 天", async ({ page: p, app, backend, t }) => {
  const group = p.getByRole("banner").getByRole("group", { name: t.ui.shell.range });
  const button = (preset: "7d" | "90d" | "1y") => group.getByRole("button", { name: t.ui.shell.ranges[preset], exact: true });
  const note = p.getByRole("status").filter({ hasText: t.ui.pops.rangeFellBack.split("{chosen}")[1] });
  await app.open(paths.node("node-2"));
  await button("90d").click();
  await app.settled();
  const asked = backend.callsTo("GET /api/v2/node-metrics/{name}/history").at(-1)!.query;
  expect(daysBetween(asked)).toBe(90);
  await expect(note).toHaveCount(0);

  await app.open(paths.logs());
  await expect(button("90d")).toHaveCount(0);
  await expect(button("7d")).toHaveAttribute("aria-pressed", "true");
  await expect(note).toBeVisible();

  await app.open(paths.service("shop", "checkout"));
  await expect(button("90d")).toHaveAttribute("aria-pressed", "true");
  await expect(note).toHaveCount(0);
});

test("首页没有时间范围，也不提示落回", async ({ page: p, app, t }) => {
  await chooseRange(p, "1y");
  await app.open(paths.home());
  await expect(p.getByText(t.ui.pops.rangeFellBack.split("{chosen}")[1])).toHaveCount(0);
});

test("指着一格：写平均、最低、最高，那一格从什么时候起、多长；今天不满一天，写只有几小时有数", async ({ page: p, app, t }) => {
  const h = t.ui.history;
  await chooseRange(p, "90d");
  await app.open(paths.node("node-1"));
  const cpu = p.locator(".plot.m-cpu");
  await expect(cpu.getByText(h.latest.day)).toBeVisible();
  await cpu.locator(".chart svg").scrollIntoViewIfNeeded();
  const box = (await cpu.locator(".chart svg").boundingBox())!;
  await p.mouse.move(box.x + box.width - 1, box.y + 40);
  await expect(cpu.getByText(h.partial.replace("{n}", "3"))).toBeVisible();
  await expect(cpu.getByText("02-01 09:00 起的 24 小时")).toBeVisible();
  await expect(cpu.getByText(h.average, { exact: true })).toBeVisible();
  await expect(cpu.locator(".lg")).toContainText(/最低 \d+%，最高 \d+%/);
  await p.mouse.move(box.x + box.width * 0.9, box.y + 40);
  await expect(cpu.getByText("只有")).toHaveCount(0);
  await expect(cpu.locator(".ar-at")).toContainText("01-30 09:00");
});

test("刚装上：写明从哪天起有数、图画最近多久；没有存的那几样不出现，也不说没有数据", async ({ page: p, app, t }) => {
  const s = t.ui.infra.node.charts;
  await chooseRange(p, "1y");
  await app.open(paths.node("node-1"));
  await expect(p.locator(".hs-note")).toContainText("从 01-25 12:00 起才有数");
  await expect(p.locator(".hs-note")).toContainText("最近 21 天");
  await expect(p.locator(".hs-blank")).toHaveCount(7);
  await expect(p.getByText(s.titles.memPressure, { exact: true })).toHaveCount(0);
  await expect(p.getByText(s.none.split("{what}")[0])).toHaveCount(0);
});

test("关过几天机：线断开成两段", async ({ page: p, app }) => {
  await chooseRange(p, "90d");
  await app.open(paths.machine("report-vm"));
  const line = await p.locator(".plot.m-cpu .ar-top").getAttribute("d");
  expect(line!.match(/M/g)).toHaveLength(2);
});

test("自己选很早以前的一段：图照画，谁在用收成一行、不去取", async ({ page: p, app, backend, t }) => {
  await chooseRange(p, custom(40, 30));
  await app.open(paths.node("node-2"));
  await expect(p.locator(".hs-note")).toBeVisible();
  await expect(p.getByText(t.ui.history.weekOnly.programsGone)).toBeVisible();
  await expect(p.locator(".use")).toHaveCount(0);
  expect(backend.callsTo("GET /api/v2/node-metrics/{name}/history").at(-1)!.query.start).toBe(ago(40 * DAY));
});

test("服务 1 年：图按命名空间与环境取整年的，别的几块取 7 天并写明；最慢的一小时指着就写", async ({ page: p, app, backend, t }) => {
  const h = t.ui.history;
  await chooseRange(p, "1y");
  await app.open(paths.service("shop", "checkout"));
  const series = backend.callsTo("GET /api/v2/observe/traces/services/{name}/series").at(-1)!.query;
  expect([daysBetween(series), series.namespace, series.env]).toEqual([365, "shop", "prod"]);
  expect(backend.callsTo("GET /api/v2/observe/services/{namespace}/{name}").at(-1)!.query.time_range).toBe("7d");
  await expect(p.getByText(h.weekOnly.overview)).toBeVisible();
  const latency = p.locator(".plot.svc-latency");
  await latency.locator(".chart svg").scrollIntoViewIfNeeded();
  const box = (await latency.locator(".chart svg").boundingBox())!;
  await p.mouse.move(box.x + box.width / 2, box.y + 60);
  await expect(latency.locator(".lg")).toContainText(/最慢的一小时 11:00：\d+ 毫秒/);
  await p.getByRole("tab", { name: t.ui.services.detail.tabs.operations }).or(p.getByRole("link", { name: t.ui.services.detail.tabs.operations })).first().click();
  await expect(p.getByText(h.weekOnly.operations)).toBeVisible();
});

test("服务选了 7 天以前开始的一段：图看存着的，写明接口从哪一刻起才有数", async ({ page: p, app, backend, t }) => {
  backend.on("GET /api/v2/observe/services/{namespace}/{name}", { ...checkoutDetail, operationsFrom: ago(7 * DAY) });
  await chooseRange(p, custom(20, 0));
  await app.open(paths.service("shop", "checkout"));
  await expect(p.locator(".hs-note")).toBeVisible();
  await expect(p.getByText(t.ui.history.weekOnly.from.replace("{time}", "01-25 12:00"))).toBeVisible();
});
