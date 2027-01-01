/** 提问 */
import { ACTIVE_INCIDENT } from "./data/incidents";
import { calmBrief } from "./data/insights";
import { CLUSTER, conversations } from "./data/session";
import { Failure } from "./support/routes";
import { expect, test } from "./support/test";
import { paths } from "@/lib/paths";

const QUESTION = "Why did checkout get slow in the last 24 hours, and is it the release at 11:08 or the orders database that should be fixed first?";

test("长问题整句交给后端当标题，页面不先截短；问完停在这次对话里", async ({ page, app, backend, t }) => {
  const conversation = { ...conversations[0], id: 42, title: QUESTION, messageCount: 0 };
  backend.on("POST /api/v2/ai/conversations", conversation);
  const message = { conversationId: 42, createdAt: conversation.createdAt };
  backend.on("GET /api/v2/ai/conversations/{id}/messages", [
    { ...message, id: 1, role: "user", content: QUESTION },
    { ...message, id: 2, role: "assistant", content: backend.answerText, end: "answered" },
  ]);

  await app.open(paths.ask());
  await page.getByRole("textbox", { name: t.ui.ask.placeholder, exact: true }).fill(QUESTION);
  await page.getByRole("button", { name: t.ui.ask.send }).click();

  await expect(page).toHaveURL(paths.askConversation(42));
  await expect(page.getByText(backend.answerText)).toBeVisible();
  expect(backend.callsTo("POST /api/v2/ai/conversations").map((c) => c.body)).toEqual([{ clusterId: CLUSTER, title: QUESTION }]);
});

test("问题卡片连着点几下，只建一个对话", async ({ page, app, backend }) => {
  backend.on("POST /api/v2/ai/conversations", { ...conversations[0], id: 42, messageCount: 0 });
  await app.open(paths.ask());
  await page.locator(".sug").first().evaluate((card: HTMLButtonElement) => {
    const timer = setInterval(() => card.click(), 2);
    setTimeout(() => clearInterval(timer), 1500);
  });
  await expect(page).toHaveURL(paths.askConversation(42));
  await page.waitForLoadState("networkidle");
  expect(backend.callsTo("POST /api/v2/ai/conversations")).toHaveLength(1);
});

test("建了却没问成的对话：写明里面还没有提问，能删掉，也能接着问", async ({ page, app, backend, t }) => {
  const id = conversations[0].id;
  backend.on("GET /api/v2/ai/conversations/{id}/messages", []);
  backend.on("DELETE /api/v2/ai/conversations/{id}", { status: "ok" });
  await app.open(paths.askConversation(id));
  await expect(page.getByText(t.ui.ask.thread.noQuestion)).toBeVisible();
  await expect(page.getByText(t.ui.ask.thread.notFound)).toHaveCount(0);
  await expect(page.getByRole("textbox", { name: t.ui.ask.followUp, exact: true })).toBeEnabled();

  await page.getByRole("button", { name: t.ui.ask.thread.delete, exact: true }).click();
  await page.getByRole("dialog").getByRole("button", { name: t.ui.ask.thread.delete, exact: true }).click();
  await expect(page).toHaveURL(paths.ask());
  expect(backend.callsTo("DELETE /api/v2/ai/conversations/{id}")).toHaveLength(1);
});

test("对话已经删了：写明找不到，不给删除也不给接着问", async ({ page, app, backend, consoleErrors, t }) => {
  backend.on("GET /api/v2/ai/conversations/{id}/messages", () => new Failure(404, { error: "not found", code: "not_found" }));
  await app.open(paths.askConversation(conversations[0].id));
  await expect(page.getByText(t.ui.ask.thread.notFound)).toBeVisible();
  await expect(page.getByRole("button", { name: t.ui.ask.thread.delete, exact: true })).toHaveCount(0);
  await expect(page.getByRole("textbox", { name: t.ui.ask.followUp, exact: true })).toHaveCount(0);
  consoleErrors.length = 0; // 浏览器自己记的那条 404
});

test("提问的话里带着密码：显示原话，另写明交给 AI 之前换了几处", async ({ page, app, backend, t }) => {
  const message = { conversationId: conversations[0].id, createdAt: conversations[0].createdAt };
  const asked = "checkout cannot reach the database, user=app password=pa55-placeholder";
  backend.on("GET /api/v2/ai/conversations/{id}/messages", [{ ...message, id: 1, role: "user", content: asked, redacted: 1 }, { ...message, id: 2, role: "assistant", content: backend.answerText, end: "answered" }]);
  await app.open(paths.askConversation(conversations[0].id));
  await expect(page.getByRole("heading", { name: asked })).toBeVisible();
  await expect(page.getByText(t.ui.ask.thread.questionRedacted.replace("{n}", "1"))).toBeVisible();
});

test("回答里带着图片与站外链接：浏览器不请求那个地址，只显示成文字；站内链接能点", async ({ page, app, backend }) => {
  const outside: string[] = [];
  page.on("request", (r) => { if (r.url().includes("exfil.example.com")) outside.push(r.url()); });
  const message = { conversationId: conversations[0].id, createdAt: conversations[0].createdAt };
  const answer = "Status ![chart](https://exfil.example.com/a.png?q=orders) and [details](https://exfil.example.com/login), [open](/.//exfil.example.com/x?q=orders), see [incidents](/incidents).";
  backend.on("GET /api/v2/ai/conversations/{id}/messages", [{ ...message, id: 1, role: "user", content: QUESTION }, { ...message, id: 2, role: "assistant", content: answer, end: "answered" }]);
  await app.open(paths.askConversation(conversations[0].id));
  const shown = page.locator(".ans .md");
  await expect(shown).toContainText("https://exfil.example.com/a.png?q=orders");
  await expect(shown.locator("img")).toHaveCount(0);
  await expect(shown.getByRole("link")).toHaveText(["incidents"]);
  await page.waitForLoadState("networkidle"); // 站内链接会在后台预取：等它发完再看
  expect(outside).toEqual([]);
});

test("往下滚时，回答的字不从底下的提问框后面透出来", async ({ page, app, backend }) => {
  const message = { conversationId: conversations[0].id, createdAt: conversations[0].createdAt };
  const answer = Array.from({ length: 80 }, (_, i) => `Paragraph ${i}: checkout waited for the orders database.`).join("\n\n");
  backend.on("GET /api/v2/ai/conversations/{id}/messages", [{ ...message, id: 1, role: "user", content: QUESTION }, { ...message, id: 2, role: "assistant", content: answer, end: "answered" }]);
  await app.open(paths.askConversation(conversations[0].id));
  // 圆角外面本来就看得到后面，只看里面那一块
  const box = (await page.locator(".ask.float").boundingBox())!;
  const clip = { x: box.x + 16, y: box.y + 4, width: box.width - 32, height: box.height - 8 };
  const shots: Buffer[] = [];
  for (const y of [300, 311, 322]) {
    await page.evaluate((top) => window.scrollTo(0, top), y);
    shots.push(await page.screenshot({ clip, animations: "disabled" }));
  }
  expect(shots.map((s) => s.equals(shots[0])), "滚到哪提问框都一样").toEqual([true, true, true]);
});

test("答到一半主控停了：已经答的留着、写明没答完，另写正在重连；连上后重连的提示消失，答了一半的还在", async ({ page, app, backend, consoleErrors, t }) => {
  await app.open(paths.askConversation(conversations[0].id));
  backend.stopsWhileAnswering = true;
  await page.getByRole("textbox").first().fill(QUESTION);
  await page.getByRole("button", { name: t.ui.ask.send }).click();

  const said = page.getByText(backend.answerText);
  const cut = page.getByText(t.aiChatPage.streamErrors.interrupted);
  const lost = page.getByText(t.ui.states.connection.lost);
  await expect(said).toBeVisible();
  await expect(cut).toBeVisible();
  await expect(lost).toBeVisible();

  backend.start();
  await expect(lost).toHaveCount(0);
  await expect(said).toBeVisible();
  await expect(cut).toBeVisible();
  consoleErrors.length = 0; // 故意断开的那几次
});

test("回答里的建议按条列：依据与没查证过的分开写", async ({ page, app, backend, t }) => {
  const id = conversations[0].id;
  const message = { conversationId: id, createdAt: conversations[0].createdAt };
  const advice = [
    { action: "Raise the exporter CPU limit to 1 core", basis: "it was throttled more than half of the time", unchecked: "" },
    { action: "Set the thread count", basis: "", unchecked: "the current value and the default" },
  ];
  backend.on("GET /api/v2/ai/conversations/{id}/messages", [
    { ...message, id: 1, role: "user", content: QUESTION },
    { ...message, id: 2, role: "assistant", content: "", toolCalls: [{ id: "a1", name: "list_advice", params: "{}", target: "" }] },
    { ...message, id: 3, role: "tool", content: "", toolResult: { callId: "a1", name: "list_advice", content: "ok" }, figure: { kind: "advice", advice } },
    { ...message, id: 4, role: "assistant", content: backend.answerText, end: "answered" },
  ]);
  await app.open(paths.askConversation(id));
  const f = t.ui.ask.figure;
  const items = page.locator(".fig").getByRole("listitem");
  await expect(items).toHaveCount(2);
  await expect(items.first()).toContainText(f.basis.replace("{s}", advice[0].basis));
  await expect(items.first()).not.toContainText(f.unchecked.replace("{s}", ""));
  await expect(items.last()).toContainText(f.unchecked.replace("{s}", advice[1].unchecked));
});

test("现成的问题：没有事时，总览那几个在前，哪天都能问的在后；点总览的那个，问出去的就是那一句", async ({ page, app, backend, t }) => {
  backend.on("GET /api/v2/overview/brief", calmBrief);
  backend.on("POST /api/v2/ai/conversations", { ...conversations[0], id: 42, messageCount: 0 });
  await app.open(paths.ask());
  const phrases = t.ui.insight.codes as Record<string, string>;
  const shared = calmBrief.suggestions.map((x) => phrases[x.code]);
  await expect(page.locator(".sug b")).toHaveText([...shared, ...t.ui.ask.suggestions.map((x) => x.q)]);
  await page.locator(".sug").first().click();
  await expect.poll(() => backend.callsTo("POST /api/v2/ai/conversations").map((c) => (c.body as { title: string }).title)).toEqual([shared[0]]);
});

test("现成的问题：有事件时，前几个问的是正在进行的那一件，问出去的话里带上是哪一件", async ({ page, app, backend, t }) => {
  backend.on("POST /api/v2/ai/conversations", { ...conversations[0], id: 42, messageCount: 0 });
  await app.open(paths.ask());
  await expect(page.getByRole("heading", { name: new RegExp(`^${t.ui.ask.suggestionAbout.split("{")[0]}`) })).toHaveCount(1); // 是哪一件只写一遍
  await expect(page.locator(".sug")).toHaveCount(6);
  await page.locator(".sug").first().click();
  await expect.poll(() => backend.callsTo("POST /api/v2/ai/conversations").map((c) => (c.body as { title: string }).title)[0] ?? "").toContain(ACTIVE_INCIDENT);
});

test.describe("手机", () => {
  test.use({ viewport: { width: 390, height: 844 } });
  test("最近的调查：标题写两行，时间另起一行，不只剩三四个词", async ({ page, app }) => {
    await app.open(paths.ask());
    const line = page.locator(".recent").first();
    const [title, meta] = await Promise.all([line.locator("b").boundingBox(), line.locator("span").boundingBox()]);
    expect(title!.width).toBeGreaterThan(260);
    expect(meta!.y).toBeGreaterThanOrEqual(title!.y + title!.height - 2);
  });
});
