/** 基础设施页的「集群底层」：都正常收成一行；有问题、不知道时四行都列；旧版主控、访客、手机宽度 */
import { LANGUAGES } from "@/i18n/language-preference";
import type { Page } from "@playwright/test";
import { paths } from "@/lib/paths";
import { ACTIVE_INCIDENT } from "../data/incidents";
import { infraData } from "../data/infra";
import { Failure, type Schemas } from "../support/routes";
import { expect, test } from "../support/test";

const KEY = "GET /api/v2/observe/platform";
const fine = infraData[KEY];

type Row = Schemas["PlatformRow"];
const withRows = (tone: Row["tone"], rows: Row[]) => ({ ...fine, data: { ...fine.data, tone, rows } });
const [network, disk, etcd, dns] = fine.data.rows;

const drops: Schemas["PlatformDrops"] = { tone: "warn", lines: [
  { code: "platform.drops.new", params: { node: "node-2", reason: "policy_denied", minutes: 10, count: 57 } },
  { code: "platform.drops.more", params: { node: "node-3", reason: "endpoint_not_ready", raw: "DROP_EP_NOT_READY", minutes: 10, count: 1290, usual: 40 } },
] };
const withDrops = (data: Schemas["PlatformHealthEnvelope"], value: Schemas["PlatformHealth"]["drops"]) => ({ ...data, data: { ...data.data, drops: value } });

const broken = withDrops(withRows("crit", [
  { ...network, tone: "crit", text: { code: "platform.network.broken", params: { node: "node-2", from: "node-1" } }, subject: "_cluster/node/node-2", incidentId: ACTIVE_INCIDENT },
  { ...disk, tone: "warn", text: { code: "platform.disk.pending", params: { node: "node-1", device: "sda", measure: "flush", ms: 7798 } } },
  etcd,
  { ...dns, tone: "unknown", text: { code: "platform.dns.no_domain", params: {} } },
]), null);

/** 「集群底层」那张卡片（四行都列出来时有标题） */
const cardOf = (page: Page, title: string) => page.locator(".card", { has: page.getByRole("heading", { name: title }) });

test("四行都正常：收成一行，写从哪台看、多久以前", async ({ page: p, app, t }) => {
  await app.open(paths.infra());
  const card = p.locator(".card", { hasText: t.ui.platform.fine });
  await expect(card).toContainText("node-1");
  await expect(card).toContainText("20");
  expect((await card.boundingBox())!.height).toBeLessThan(50);
});

test("有问题：四行都列，说清是哪台哪一层，点得到那起事件", async ({ page: p, app, backend, t }) => {
  backend.on(KEY, broken);
  await app.open(paths.infra());
  const card = cardOf(p, t.ui.platform.title);
  for (const text of ["从 node-1 连不上 node-2 上的 Pod，节点本身是通的", "node-1 的 sda 刷写平均要 7.8 秒，再看一会儿", "3 个 API server 的 etcd 都答得上，最慢 12 毫秒", "认不出集群域名"]) {
    await expect(card.getByText(text)).toBeVisible();
  }
  for (const tone of ["crit", "warn", "ok", "unknown"] as const) await expect(card.getByText(t.ui.platform.tones[tone], { exact: true })).toHaveCount(1);
  await card.getByRole("link", { name: t.ui.platform.openIncident }).click();
  await p.waitForURL(`**${paths.incident(ACTIVE_INCIDENT)}`);
});

test("丢包比平时多：四行正常也列出来，写是哪台、为什么；四行的状态不变", async ({ page: p, app, backend, t }) => {
  backend.on(KEY, withDrops(fine, drops));
  await app.open(paths.infra());
  const card = cardOf(p, t.ui.platform.title);
  await expect(card.getByText("node-2 开始丢包：被网络策略拒绝，最近 10 分钟 57 个，平时几乎没有")).toBeVisible();
  const line = card.getByText("node-3 丢包比平时多：目的 Pod 还没起来，最近 10 分钟 1290 个，平时多在 40 个以内");
  await expect(line).toBeVisible();
  // 网络插件自己的写法放在悬停里，不直接给人看
  await expect(line).toHaveAttribute("title", "DROP_EP_NOT_READY");
  await expect(card.getByText("DROP_EP_NOT_READY")).toHaveCount(0);
  await expect(card.getByText(t.ui.platform.tones.ok, { exact: true })).toHaveCount(4);
  await expect(card.getByText(t.ui.platform.tones.warn, { exact: true })).toHaveCount(1);
});

for (const [name, value] of [["没有采集", null], ["还不知道平时多少", { tone: "unknown", lines: [{ code: "platform.drops.learning", params: {} }] }]] as const) {
  test(`丢包${name}：照样收成一行，列出来时不写成出事`, async ({ page: p, app, backend, t }) => {
    const none = value as Schemas["PlatformHealth"]["drops"];
    backend.on(KEY, withDrops(fine, none));
    await app.open(paths.infra());
    await expect(p.locator(".card", { hasText: t.ui.platform.fine })).toBeVisible();
    backend.on(KEY, withDrops(broken, none));
    await p.reload();
    const card = cardOf(p, t.ui.platform.title);
    await expect(card.getByText("认不出集群域名")).toBeVisible();
    await expect(card.getByText(t.ui.platform.drops, { exact: true })).toHaveCount(value ? 1 : 0);
  });
}

test("旧版 Agent 不带这一段：写要升级，不写正常", async ({ page: p, app, backend, t }) => {
  const old = (row: Row): Row => ({ ...row, tone: "unknown", text: { code: "platform.unknown.old_agent", params: {} } });
  backend.on(KEY, { ...fine, data: { checkedAt: null, fromNode: "", tone: "unknown", drops: null, rows: [old(network), disk, old(etcd), old(dns)] } });
  await app.open(paths.infra());
  await expect(p.getByText(t.ui.platform.words["platform.unknown.old_agent"])).toHaveCount(3);
  await expect(p.getByText(t.ui.platform.fine)).toHaveCount(0);
});

test("旧版主控没有这个接口：写一行，页面其余照常", async ({ page: p, app, backend, consoleErrors, t }) => {
  backend.on(KEY, () => new Failure(404, { error: "not found", code: "not_found" }));
  await app.open(paths.infra());
  await expect(p.getByText(t.ui.platform.oldMaster)).toBeVisible();
  await expect(p.getByRole("heading", { name: t.ui.infra.namespaces.title })).toBeVisible();
  consoleErrors.length = 0; // 浏览器自己记的那条 404
});

test.describe("访客", () => {
  test.use({ viewer: "guest" });

  test("看得到，与登录的人一样", async ({ page: p, app, backend, t }) => {
    backend.on(KEY, broken);
    await app.open(paths.infra());
    await expect(cardOf(p, t.ui.platform.title).getByText("node-2")).toBeVisible();
  });
});

for (const language of LANGUAGES) {
  test.describe(`400 宽 ${language}`, () => {
    test.use({ viewport: { width: 400, height: 860 }, language });

    test("每一行的话都看得全，不出横向滚动条", async ({ page: p, app, backend, t }) => {
      backend.on(KEY, withDrops(broken, drops));
      await app.open(paths.infra());
      const card = cardOf(p, t.ui.platform.title);
      await expect(card).toBeVisible();
      const overflow = await card.evaluate((box) => ({
        scroll: box.scrollWidth - box.clientWidth,
        cut: [...box.querySelectorAll("dt,dd")].filter((n) => n.scrollWidth > n.clientWidth + 1 || n.getBoundingClientRect().right > box.getBoundingClientRect().right).length,
      }));
      expect(overflow).toEqual({ scroll: 0, cut: 0 });
    });
  });
}
