/** SLO 看 90 天、按 30 天判：顶上的几档、那一段里的读数、存着的不满时怎么写、按天的柱、改目标 */
import { customRangeValue } from "@/ui/hooks/useUiRange";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { HOST } from "./data/slo";
import { sloKept, storedSloPage } from "./data/slo-long";
import { ago, DAY, NOW } from "./data/time";
import { chooseRange } from "./pages";
import { expectFits } from "./support/fits";
import { all } from "./support/many";
import { addProbe } from "./support/page-checks";
import { expect, test } from "./support/test";

const LIST = "GET /api/v2/slo/domains/v2";

test("带着 1 年到 SLO：没有这一档，按 90 天看并写明，不说只留 7 天；到节点页还是 1 年", async ({ page: p, app, backend, t }) => {
  const group = p.getByRole("banner").getByRole("group", { name: t.ui.shell.range });
  const button = (preset: "90d" | "1y") => group.getByRole("button", { name: t.ui.shell.ranges[preset], exact: true });
  const ranges = t.ui.shell.ranges;
  await chooseRange(p, "1y");
  await app.open(paths.slo());
  await expect(button("1y")).toHaveCount(0);
  await expect(button("90d")).toHaveAttribute("aria-pressed", "true");
  await expect(p.getByText(fill(t.ui.pops.rangeFellBackLong, { chosen: ranges["1y"], shown: ranges["90d"] }))).toBeVisible();
  expect(backend.callsTo(LIST).at(-1)!.query.since).toBe("90d");
  await app.open(paths.node("node-2"));
  await expect(button("1y")).toHaveAttribute("aria-pressed", "true");
});

test("带着 90 天到 SLO：顶上不提示；右边写那 90 天的读数与只有多久的数据，表与达标照旧按 7 天", async ({ page: p, app, t }) => {
  await chooseRange(p, "90d");
  await app.open(paths.slo());
  await expect(p.getByText(t.ui.pops.rangeFellBack.split("{chosen}")[1])).toHaveCount(0);
  const side = p.locator(".slo-side");
  await expect(side).toContainText(/最近 90 天：成功率 99\.\d+%，P95 \d+ 毫秒，共 [\d,]+ 个请求，失败 [\d,]+ 个。只有 7 天的数据，从 01-25 12:00 起。/);
  await expect(side).toContainText(fill(t.ui.slo.side.outlook.exhausted, { over: "2,227" }));
  await side.getByRole("button", { name: t.ui.slo.probes.series }).click();
  await expect(side).toContainText(t.ui.slo.probes.seriesWeek);
});

test("存满了：不写只有多久；出错的柱、走势、三类状态码都是 90 天的", async ({ page: p, app, backend, t }) => {
  const s = t.ui.slo;
  all(backend, sloKept("full"));
  await addProbe(p);
  await chooseRange(p, "90d");
  await app.open(paths.slo());
  const side = p.locator(".slo-side");
  await expect(side.getByText(/只有 .* 的数据|只有 .*的数据/)).toHaveCount(0);
  await side.getByRole("button", { name: s.side.failed }).click();
  await side.getByRole("button", { name: s.side.evidence }).click();
  await expect(side).toContainText(s.detail.code["2xx/3xx"]);
  await expect(side).toContainText(fill(s.detail.budgetSub, { days: 7, step: "1 天" }));
  // 最多的那天在 40 天前：链路与错误已经没有了，写明只看得到个数
  await expect(side).toContainText(/链路与错误最早只留到 .*，这一段只看得到个数。/);
  await expect(side.getByRole("link", { name: /服务端错误/ })).toHaveCount(0);
  await expectFits(p);
});

test("中间关过几天：柱照时刻摆，那几天空着、点不了；走势断开", async ({ page: p, app, backend, t }) => {
  const s = t.ui.slo;
  all(backend, sloKept("gap"));
  await chooseRange(p, "90d");
  await app.open(paths.slo());
  const side = p.locator(".slo-side");
  await side.getByRole("button", { name: s.side.failed }).click();
  const bars = side.getByRole("img", { name: s.errors.label5xx });
  await expect(bars.locator(".hs-blank")).toHaveCount(8);
  await expect(bars.locator("g")).toHaveCount(61);
  await bars.locator(".hs-blank").first().hover();
  await expect(side.locator(".tt")).toContainText(s.errors.noDay);
  await side.getByRole("button", { name: s.side.evidence }).click();
  const line = await side.locator(".chart .ln").first().getAttribute("d");
  expect(line!.match(/M/g)).toHaveLength(2);
});

test("自己选的 30 天：选完过了几个小时还是最近 30 天；与判的是同一段时不再写一遍", async ({ page: p, app, backend, t }) => {
  const s = t.ui.slo;
  await chooseRange(p, customRangeValue(ago(30 * DAY), NOW, Date.parse(NOW)));
  backend.on(LIST, storedSloPage("30d", "full"));
  await app.open(paths.slo());
  expect(backend.callsTo(LIST).at(-1)!.query).toMatchObject({ from: ago(30 * DAY), to: NOW });
  await expect(p.locator(".slo-side")).toContainText(`${s.windows["30d"]}：`);

  const page = storedSloPage("30d", "week");
  backend.on(LIST, { ...page, domains: page.domains.map((d) => ({ ...d, target: { ...d.target, windowDays: 30 }, partialData: { spanSeconds: 7 * DAY, enough: true } })) });
  await app.open(paths.slo());
  await expect(p.locator(".slo-side")).toContainText(fill(s.side.partial, { data: "7 天", target: "30 天" }));
  await expect(p.locator(".slo-side")).not.toContainText(`${s.windows["30d"]}：`);
});

test("改目标：换成 30 天、90 天而数据还不满时写先照多少天的判；换回现在的、存满了的不写", async ({ page: p, app, backend, t }) => {
  const s = t.ui.slo.target;
  await app.open(paths.slo(HOST));
  await p.getByRole("button", { name: s.edit, exact: true }).click();
  const dialog = p.getByRole("dialog");
  const pick = (n: number) => dialog.getByRole("button", { name: fill(s.days, { n }), exact: true }).click();
  const note = dialog.getByText(fill(s.held, { data: "7 天" }));
  await expect(note).toHaveCount(0);
  await pick(30);
  await expect(note).toBeVisible();
  await pick(90);
  await expect(note).toBeVisible();
  await pick(7);
  await expect(note).toHaveCount(0);
  all(backend, sloKept("full"));
  await app.open(paths.slo(HOST));
  await p.getByRole("button", { name: s.edit, exact: true }).click();
  await pick(90);
  await app.settled();
  await expect(note).toHaveCount(0);
});
