/** 设置 · AI 的密钥：一家厂商填一次，接多少个模型都用它；换了去处要重新填；还有模型在用时不给删、先说清楚 */
import type { ProviderListResponse } from "@/api/ai-provider";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { mockProviderList } from "@/mock/ai-settings/data";
import { Failure } from "./support/routes";
import { expect, test } from "./support/test";

const page = paths.settings("ai");
const claude = { id: 5, name: "", provider: "anthropic", baseUrl: "", state: "set", masked: "sk-a****5678", updatedAt: "2026-12-01T00:00:00Z" } as const;
const model = (id: number, name: string): ProviderListResponse["providers"][number] => ({ ...mockProviderList.providers[1], id, name, keyId: 5, provider: "anthropic", model: "claude-haiku", apiKeyMasked: claude.masked, roles: [] });
const list = (names: string[]): ProviderListResponse => ({
  ...mockProviderList,
  providers: names.map((name, i) => model(i + 1, name)),
  keys: [{ ...claude, usedBy: names.map((name, i) => ({ id: i + 1, name, model: "claude-haiku" })) }],
});

test("第二个模型用已有的密钥：不用再填，只选模型", async ({ page: browser, app, backend, t }) => {
  backend.on("GET /api/v2/ai/providers", list(["Haiku"]));
  backend.on("POST /api/v2/ai/providers", model(2, "Opus"));
  await app.open(page);
  await browser.getByRole("button", { name: t.ui.ai.connect }).click();
  const dialog = browser.getByRole("dialog");
  await expect(dialog.getByRole("combobox", { name: t.ui.credentials.keys.which })).toHaveValue("5");
  await expect(dialog.locator("input[type=password]")).toHaveCount(0);
  await dialog.getByRole("textbox", { name: t.ui.ai.providerModal.name }).fill("Opus");
  await dialog.getByRole("button", { name: t.ui.common.save }).click();
  await expect(dialog).toHaveCount(0);
  expect(backend.callsTo("POST /api/v2/ai/providers").map((c) => c.body)).toEqual([expect.objectContaining({ name: "Opus", keyId: 5 })]);
});

test("一把密钥都没有：接入第一个模型时一起填", async ({ page: browser, app, backend, t }) => {
  const k = t.ui.credentials.keys;
  backend.on("GET /api/v2/ai/providers", { ...list([]), keys: [] });
  backend.on("POST /api/v2/ai/keys", { ...claude, id: 9, usedBy: [] });
  backend.on("POST /api/v2/ai/providers", { ...model(1, "Haiku"), keyId: 9 });
  await app.open(page);
  await expect(browser.getByText(k.empty)).toBeVisible();
  await browser.getByRole("button", { name: t.ui.ai.connect }).click();
  const dialog = browser.getByRole("dialog");
  await dialog.locator("input[type=password]").fill("placeholder-key");
  await dialog.getByRole("textbox", { name: t.ui.ai.providerModal.name }).fill("Haiku");
  await dialog.getByRole("button", { name: t.ui.common.save }).click();
  await expect(dialog).toHaveCount(0);
  expect(backend.callsTo("POST /api/v2/ai/keys")[0].body).toMatchObject({ provider: "anthropic", apiKey: "placeholder-key" });
  expect(backend.callsTo("POST /api/v2/ai/providers")[0].body).toMatchObject({ keyId: 9 });
});

test("改接口地址没重新填密钥：写明为什么，弹窗留着；填了就存下", async ({ page: browser, app, backend, consoleErrors, t }) => {
  const k = t.ui.credentials.keys;
  backend.on("GET /api/v2/ai/providers", list(["Haiku", "Opus"]));
  backend.on("PUT /api/v2/ai/keys/{id}", ({ body }) => (body.apiKey ? { ...claude, usedBy: [] } : new Failure(400, { error: "apiKey", code: "invalid_params", field: "apiKey", problem: "secret_again" })));
  await app.open(page);
  const card = browser.locator(".prov .card", { hasText: k.defaultAddress });
  await expect(card).toContainText(fill(k.usedBy, { models: ["Haiku", "Opus"].join(t.ui.join.list) }));
  await card.getByRole("button", { name: t.ui.common.edit }).click();
  const dialog = browser.getByRole("dialog");
  await expect(dialog.getByText(fill(k.affects, { models: ["Haiku", "Opus"].join(t.ui.join.list) }))).toBeVisible();
  await dialog.getByPlaceholder("https://").fill("https://proxy.example.com");
  await dialog.getByRole("button", { name: t.ui.common.save }).click();
  await expect(dialog.getByText(k.problems.secret_again)).toBeVisible();
  await dialog.locator("input[type=password]").fill("placeholder-key");
  await dialog.getByRole("button", { name: t.ui.common.save }).click();
  await expect(dialog).toHaveCount(0);
  consoleErrors.length = 0; // 浏览器自己会报那次 400
});

test("以前存下的没有密钥、却自己填了地址：密钥与模型的卡片都写明要补密钥，改的时候也写着", async ({ page: browser, app, backend, t }) => {
  const k = t.ui.credentials.keys;
  const old = list(["Haiku"]);
  const bare = { baseUrl: "https://proxy.example.com", masked: "", state: "needed" as const };
  backend.on("GET /api/v2/ai/providers", { ...old, keys: [{ ...old.keys[0], ...bare }], providers: old.providers.map((p) => ({ ...p, apiKeyMasked: "", keyState: "needed" as const, baseUrl: bare.baseUrl })) });
  await app.open(page);
  await expect(browser.getByText(k.state.needed)).toHaveCount(2);
  await browser.locator(".prov .card", { hasText: bare.baseUrl }).first().getByRole("button", { name: t.ui.common.edit }).click();
  await expect(browser.getByRole("dialog").getByText(k.state.needed)).toBeVisible();
});

test("删密钥：还有模型在用时列出是哪几个、不给删；没有模型在用才能删", async ({ page: browser, app, backend, t }) => {
  const k = t.ui.credentials.keys;
  backend.on("GET /api/v2/ai/providers", list(["Haiku", "Opus"]));
  await app.open(page);
  await browser.locator(".prov .card", { hasText: k.defaultAddress }).getByRole("button", { name: t.ui.common.delete }).click();
  const dialog = browser.getByRole("dialog");
  await expect(dialog.getByText(fill(k.inUseBody, { models: ["Haiku", "Opus"].join(t.ui.join.list) }))).toBeVisible();
  await expect(dialog.getByRole("button", { name: t.ui.common.delete })).toHaveCount(0);
  await dialog.getByRole("button", { name: k.understood }).last().click();
  expect(backend.callsTo("DELETE /api/v2/ai/keys/{id}")).toEqual([]);

  backend.on("GET /api/v2/ai/providers", list([]));
  backend.on("DELETE /api/v2/ai/keys/{id}", { status: "deleted" });
  await app.open(page);
  await browser.locator(".prov .card", { hasText: k.unused }).getByRole("button", { name: t.ui.common.delete }).click();
  await dialog.getByRole("button", { name: t.ui.common.delete }).click();
  await expect(dialog).toHaveCount(0);
  expect(backend.callsTo("DELETE /api/v2/ai/keys/{id}").map((c) => c.params.id)).toEqual(["5"]);
});
