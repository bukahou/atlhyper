/**
 * 在页面之间交接「要问的话」：只放在内存里（⛔ 不放进网址——问题里可能有不该进浏览历史和日志的内容）。
 * - 草稿：别处点了建议的问题，跳到新建调查页时填进输入框，由人确认后再发
 * - 待发：新建调查页建好对话后跳到回答页，回答页取出来发出去（只取一次）
 */
let draft = "";
const pending = new Map<string, string>();

export function setAskDraft(text: string) {
  draft = text;
}

/** 读草稿（不清掉：开发模式下初始化会跑两次）；发出去或离开页面时再 clearAskDraft */
export function readAskDraft(): string {
  return draft;
}

export function clearAskDraft() {
  draft = "";
}

export function setPendingQuestion(conversationId: string, text: string) {
  pending.set(conversationId, text);
}

export function takePendingQuestion(conversationId: string): string | null {
  const q = pending.get(conversationId) ?? null;
  pending.delete(conversationId);
  return q;
}
