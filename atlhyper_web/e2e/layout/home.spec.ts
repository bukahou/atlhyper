/** 总览的版面：说有异常就写出是哪几个；并排的两张卡差不多高 */
import { paths } from "@/ui/paths";
import { insightsData } from "../data/insights";
import { services, servicesData } from "../data/services";
import { sloData } from "../data/slo";
import { expect, test } from "../support/test";
import { contentHeights, expectOnFirstScreen } from "./support";

const brief = insightsData["GET /api/v2/overview/brief"];

test("有异常信号但没有事件：写出是哪几个对象，点得过去", async ({ page: p, app, backend }) => {
  const anomalies = { items: [{ type: "service", namespace: "shop", name: "checkout" }, { type: "ingress", namespace: "shop", name: "web-80", host: "shop.example.com" }, { type: "node", namespace: "", name: "node-2" }], more: 2 };
  backend.on("GET /api/v2/overview/brief", { ...brief, state: "calm", pill: "watch", tone: "warn", incidentId: null, title: { code: "brief.calm_anomalies", params: { count: 5 } }, anomalies });
  await app.open(paths.home());
  const who = p.locator(".hero-who");
  await expectOnFirstScreen(p, who);
  await expect(who).toContainText("另外 2 个");
  const hrefs = await who.locator("a").evaluateAll((links) => links.map((a) => a.getAttribute("href")));
  expect(hrefs).toEqual([paths.service("shop", "checkout"), paths.slo("shop.example.com"), paths.node("node-2")]);
});

test("服务与对外入口两张卡：各列几个，差不多高", async ({ page: p, app, backend, t }) => {
  const list = sloData["GET /api/v2/slo/domains/v2"];
  backend.on("GET /api/v2/slo/domains/v2", { ...list, domains: Array.from({ length: 17 }, (_, i) => ({ ...list.domains[i % 3], domain: `site-${i}.example.com` })) });
  const rows = Array.from({ length: 9 }, (_, i) => ({ ...services[0], name: `service-${i}` }));
  backend.on("GET /api/v2/observe/services", { ...servicesData["GET /api/v2/observe/services"], items: rows });
  await app.open(paths.home());
  const card = (title: string) => p.locator(".card", { has: p.getByRole("heading", { name: new RegExp(`^${title}`) }) });
  const [a, b] = await contentHeights([card(t.ui.home.services.title), card(t.ui.home.ingress.title)]);
  expect(Math.abs(a - b), `${a} 与 ${b}`).toBeLessThan(80);
});
