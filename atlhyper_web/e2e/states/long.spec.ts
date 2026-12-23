/** 名字到 K8s 允许的最长、列表上百条、数很大、报错好几屏：不撑宽、不压住、数不被截；中、日、英文各一遍 */
import { LANGUAGES } from "@/i18n/language-preference";
import { paths } from "@/ui/paths";
import { AI_CALL } from "../data/ai";
import { NEW_ERROR } from "../data/errors";
import { ACTIVE_INCIDENT } from "../data/incidents";
import { infraData } from "../data/infra";
import { HOST } from "../data/slo";
import { TRACE_ID } from "../data/telemetry";
import { defaultData } from "../data";
import type { FakeBackend } from "../support/backend";
import { addProbe } from "../support/page-checks";
import { OtherVersion, type RouteKey } from "../support/routes";
import { stretched } from "../support/stretch";
import { expect, test } from "../support/test";

/** 不拉长：登录、集群、新鲜度，与条数由程序定死的几样 */
const AS_IS = /auth\/|\/clusters$|freshness|autonomy|ai\/providers/;

function makeLong(backend: FakeBackend) {
  for (const [key, content] of Object.entries(defaultData)) {
    if (!key.startsWith("GET") && !key.includes("logs/query")) continue;
    if (AS_IS.test(key)) continue;
    backend.on(key as RouteKey, (async (r: unknown) => new OtherVersion(stretched(typeof content === "function" ? await (content as (r: unknown) => unknown)(r) : content))) as never);
  }
}

const PAGES: [string, string][] = [
  ["总览", paths.home()],
  ["事件", paths.incidents()],
  ["事件详情", paths.incident(ACTIVE_INCIDENT)],
  ["变更", paths.changes()],
  ["服务", paths.services()],
  ["服务依赖图", paths.serviceMap()],
  ["服务详情", paths.service("shop", "checkout")],
  ["错误", paths.errors()],
  ["错误详情", paths.error(NEW_ERROR)],
  ["AI 应用", paths.aiApps()],
  ["一次大模型调用", paths.aiCall(AI_CALL.traceId, AI_CALL.spanId, AI_CALL.service)],
  ["基础设施", paths.infra()],
  ["节点详情", paths.node("node-2")],
  ["容量", paths.capacity()],
  ["资源：Pod", paths.resources("pod")],
  ["日志", paths.logs()],
  ["一条链路", paths.trace(TRACE_ID)],
  ["SLO", paths.slo(HOST)],
  ["设置：接收人", paths.notify("recv")],
  ["设置：审计", paths.settings("audit")],
];

for (const language of LANGUAGES) {
  test.describe(language, () => {
    test.use({ language });
    for (const [name, path] of PAGES) {
      test(name, async ({ page, app, backend }) => {
        makeLong(backend);
        await addProbe(page);
        await app.open(path);
        // 日文、英文字更长，桌面看放不放得下；中文与英文再看一遍窄屏
        for (const width of language === "ja" ? [1440] : [1440, 400]) {
          await page.setViewportSize({ width, height: 900 });
          await app.settled();
          const found = await page.evaluate(() => {
            const p = window.pageProbe;
            return { sideways: p.sideways(), cut: p.cut(), spilling: p.spilling(), overlapping: p.overlapping() };
          });
          expect.soft(found, `${width} 宽`).toEqual({ sideways: [], cut: [], spilling: [], overlapping: [] });
        }
      });
    }
  });
}

test("错误的信息好几屏：列表里只露两行，一屏照样看得到好几种", async ({ page, app, backend }) => {
  makeLong(backend);
  await app.open(paths.errors());
  const rows = page.getByRole("table").getByRole("link");
  const heights = await rows.evaluateAll((all) => all.slice(0, 10).map((el) => el.getBoundingClientRect().height));
  expect(heights).toHaveLength(10);
  expect(Math.max(...heights)).toBeLessThan(120);
});

test("总览的节点上百个：只列九个，有问题的在前，写明一共几个", async ({ page, app, backend, t }) => {
  const nodes = infraData["GET /api/v2/observe/metrics/nodes"].data;
  const calm = nodes.find((x) => x.status.tone === "ok")!;
  const tight = nodes.find((x) => x.status.tone !== "ok")!;
  const many = Array.from({ length: 100 }, (_, i) => ({ ...calm, nodeName: `node-${i}` })).concat({ ...tight, nodeName: "node-tight" });
  backend.on("GET /api/v2/observe/metrics/nodes", { ...infraData["GET /api/v2/observe/metrics/nodes"], data: many });
  await app.open(paths.home());
  const cards = page.locator(".node-grid").getByRole("link");
  await expect(cards).toHaveCount(9);
  await expect(cards.first()).toContainText("node-tight");
  await expect(page.getByText(t.ui.home.nodes.asideTop.replace("{shown}", "9").replace("{n}", "101"))).toBeVisible();
});
