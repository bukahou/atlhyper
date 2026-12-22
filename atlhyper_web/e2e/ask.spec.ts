/** 提问 */
import { CLUSTER, conversations } from "./data/session";
import { expect, test } from "./support/test";
import { paths } from "@/ui/paths";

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
  await page.getByRole("textbox").first().fill(QUESTION);
  await page.getByRole("button", { name: t.ui.ask.send }).click();

  await expect(page).toHaveURL(paths.askConversation(42));
  await expect(page.getByText(backend.answerText)).toBeVisible();
  expect(backend.callsTo("POST /api/v2/ai/conversations").map((c) => c.body)).toEqual([{ clusterId: CLUSTER, title: QUESTION }]);
});
