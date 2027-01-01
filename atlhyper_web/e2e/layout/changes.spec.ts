/** 变更列表的版面：一屏放得下多少、每条先写什么。量的是画出来的位置，不是有没有那个字 */
import { paths } from "@/lib/paths";
import { fill } from "@/lib/format/template";
import { after, changes, checkoutRelease, daysOf, releaseRow, single } from "../data/changes";
import { ago, lastDay, MINUTE } from "../data/time";
import { expect, test } from "../support/test";

test.describe("变更列表", () => {
  const rows = Array.from({ length: 30 }, (_, i) => releaseRow(6 + i * 20, ["web", "controller", "worker"], `aaaaa${10 + i}`, `bbbbb${10 + i}`, after(3, i === 1 ? "still_worse" : "fine", i === 1 ? { kind: "slower", count: 2, names: ["web", "worker"] } : {})));
  const page = { window: lastDay, filters: { kinds: ["rollout" as const], origins: ["argocd" as const] }, rows: [], days: daysOf(rows), total: 90, nextOffset: null };

  test("一屏至少看得到 15 条，每条一行，先写对象和换到哪一版", async ({ page: p, app, backend }) => {
    backend.on("GET /api/v2/changes", page);
    await app.open(paths.changes());
    const lines = p.locator(".chg-ln");
    const boxes = await Promise.all((await lines.all()).map((l) => l.boundingBox()));
    const height = p.viewportSize()!.height;
    expect(boxes.filter((b) => b!.y + b!.height <= height).length).toBeGreaterThanOrEqual(15);
    await expect(lines.first()).toContainText("shop-dev");
    await expect(lines.first()).toContainText("aaaaa11 → bbbbb11"); // 之后变差了的在那一天的最前面
    await expect(lines.nth(1)).toContainText("aaaaa10 → bbbbb10");
    await expect(lines.first()).toContainText("controller、web、worker");
    await expect(p.getByText("registry.example.com")).toHaveCount(0);
    // 点开才有完整的镜像地址，几个组件各写各的
    await lines.first().click();
    await expect(p.getByText("registry.example.com/example-org/web:dev-bbbbb11")).toBeVisible();
    await expect(p.locator(".chg-facts")).toHaveCount(3);
  });

  test("看提交的按钮平时不显示，指针移上来、键盘走到时才有", async ({ page: p, app, backend, t }) => {
    backend.on("GET /api/v2/changes", { ...page, days: daysOf([single(checkoutRelease)]), total: 1 });
    await app.open(paths.changes());
    const button = p.getByRole("button", { name: t.ui.code.showCommits });
    await expect(button).toHaveCSS("opacity", "0");
    await p.locator(".chg-ln").first().hover();
    await expect(button).toHaveCSS("opacity", "1");
    await p.mouse.move(0, 0);
    await expect(button).toHaveCSS("opacity", "0");
    await p.locator(".chg-ln").first().focus();
    await p.keyboard.press("Tab");
    await expect(button).toBeFocused();
    await expect(button).toHaveCSS("opacity", "1");
    await p.keyboard.press("Enter");
    await app.settled();
    expect(backend.callsTo("GET /api/v2/code/changes")).toHaveLength(1);
  });

  const listOf = (items: Parameters<typeof daysOf>[0]) => ({ ...page, days: daysOf(items), total: items.length });
  const job = (id: string, minutes: number, result: "succeeded" | "failed") => single({ ...changes.find((x) => x.kind === "job_finished")!, id, at: ago(minutes * MINUTE), detail: { job: id, result, durationSeconds: 5 } });
  const scale = single(changes.find((x) => x.kind === "scale")!);

  test("平常事收成一行，写明各几条，点开看；没跑成的作业照列", async ({ page: p, app, backend, t }) => {
    const s = t.ui.resources.changesPage;
    backend.on("GET /api/v2/changes", listOf([job("job-1", 5, "succeeded"), job("job-2", 10, "failed"), job("job-3", 15, "succeeded"), scale, single(checkoutRelease)]));
    await app.open(paths.changes());
    await expect(p.locator(".chg")).toHaveCount(2);
    await expect(p.locator(".chg").first()).toContainText(t.ui.resources.change.jobResult.failed);
    const fold = p.getByRole("button", { name: fill(s.routine, { n: 3 }) });
    await expect(fold).toContainText(fill(s.routineKinds.job_finished, { n: 2 }));
    await expect(fold).toContainText(fill(s.routineKinds.scale, { n: 1 }));
    await fold.click();
    await expect(p.locator(".chg")).toHaveCount(5);
  });

  test("那段时间一条变更都没有：写没有变更，不当成出错", async ({ page: p, app, backend, t }) => {
    backend.on("GET /api/v2/changes", listOf([]));
    await app.open(paths.changes());
    await expect(p.getByText(t.ui.resources.changesPage.empty)).toBeVisible();
    await expect(p.getByText(t.ui.states.unreadable)).toHaveCount(0);
  });

  test("按天分段：今天、昨天，再早的写日期；行里只写几点；要的是看的人的时区", async ({ page: p, app, backend, t }) => {
    const s = t.ui.resources.changesPage;
    const at = (days: number) => single({ ...checkoutRelease, id: `chg-d${days}`, at: ago(days * 24 * 60 * MINUTE) });
    backend.on("GET /api/v2/changes", listOf([at(0), at(1), at(3)]));
    await app.open(paths.changes());
    const heads = p.locator(".chg-day h3");
    await expect(heads).toHaveText([`${s.today} 02-01 周一${fill(s.dayCount, { n: 1 })}`, `${s.yesterday} 01-31 周日${fill(s.dayCount, { n: 1 })}`, `01-29 周五${fill(s.dayCount, { n: 1 })}`]);
    await expect(p.locator(".chg time").first()).toHaveText(/^\d\d:\d\d$/);
    const [call] = backend.callsTo("GET /api/v2/changes");
    expect([call.query.by_day, call.query.tz]).toEqual(["true", "Asia/Tokyo"]);
  });

  test("换版时还改了环境变量：一行里只写还改了几处，是什么点开看", async ({ page: p, app, backend, t }) => {
    const c = t.ui.resources.change;
    backend.on("GET /api/v2/changes", listOf([single(checkoutRelease)]));
    await app.open(paths.changes());
    const line = p.locator(".chg-ln").first();
    await expect(line).toContainText(fill(c.rolloutAlso, { n: 2 }));
    await expect(p.getByText(c.envChanged)).toHaveCount(0);
    await line.click();
    await expect(p.getByText(c.envChanged)).toBeVisible();
  });
});
