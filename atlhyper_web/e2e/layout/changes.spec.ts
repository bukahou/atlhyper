/** 变更列表的版面：一屏放得下多少、每条先写什么。量的是画出来的位置，不是有没有那个字 */
import { paths } from "@/ui/paths";
import { after, releaseRow, single, checkoutRelease } from "../data/changes";
import { lastDay } from "../data/time";
import { expect, test } from "../support/test";

test.describe("变更列表", () => {
  const rows = Array.from({ length: 30 }, (_, i) => releaseRow(6 + i * 20, ["web", "controller", "worker"], `aaaaa${10 + i}`, `bbbbb${10 + i}`, after(3, i === 1 ? "still_worse" : "fine", i === 1 ? { kind: "slower", count: 2, names: ["web", "worker"] } : {})));
  const page = { window: lastDay, filters: { kinds: ["rollout" as const], origins: ["argocd" as const] }, rows, total: 90, nextOffset: null };

  test("一屏至少看得到 15 条，每条一行，先写对象和换到哪一版", async ({ page: p, app, backend }) => {
    backend.on("GET /api/v2/changes", page);
    await app.open(paths.changes());
    const lines = p.locator(".chg-ln");
    const boxes = await Promise.all((await lines.all()).map((l) => l.boundingBox()));
    const height = p.viewportSize()!.height;
    expect(boxes.filter((b) => b!.y + b!.height <= height).length).toBeGreaterThanOrEqual(15);
    await expect(lines.first()).toContainText("shop-dev");
    await expect(lines.first()).toContainText("aaaaa10 → bbbbb10");
    await expect(lines.first()).toContainText("controller、web、worker");
    await expect(p.getByText("registry.example.com")).toHaveCount(0);
    // 点开才有完整的镜像地址，几个组件各写各的
    await lines.first().click();
    await expect(p.getByText("registry.example.com/example-org/web:dev-bbbbb10")).toBeVisible();
    await expect(p.locator(".chg-facts")).toHaveCount(3);
  });

  test("看提交的按钮平时不显示，指针移上来、键盘走到时才有", async ({ page: p, app, backend, t }) => {
    backend.on("GET /api/v2/changes", { ...page, rows: [single(checkoutRelease)], total: 1 });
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
});
