/** 发送记录的标题：知道出了什么事的，写事件列表上的同一句；以前的记录没有这一样，照原来的写 */
import { paths } from "@/lib/paths";
import { settingsData } from "./data/settings";
import { expect, test } from "./support/test";

test("发送记录：标题写出了什么事，以前的记录照原来的标题", async ({ page, app, backend }) => {
  const { data } = settingsData["GET /api/v2/notify/deliveries"];
  backend.on("GET /api/v2/notify/deliveries", { message: "ok", data: [data[0], { ...data[0], id: 99, what: null }], total: 2 });
  await app.open(paths.notify("sent"));
  const rows = page.locator(".inc b");
  await expect(rows.nth(0)).toContainText("shop/checkout 变慢：P95 1.24 秒，平时最多 230 毫秒 → On-call channel");
  await expect(rows.nth(1)).toContainText("服务 shop/checkout 链路延迟升高");
});
