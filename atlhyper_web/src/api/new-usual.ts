/**
 * 把一直没回到原来水平的事件就当新的平时，与撤回
 */
import { del, post } from "./request";

/** 就当新的平时：items 是页面上看到的那几项（现在又多出来的后端不替他认，回 409） */
export async function acceptNewUsual(id: string, items: { entityKey: string; metric: string; now: number }[]): Promise<void> {
  await post(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/new-usual`, { items });
}

export async function undoNewUsual(id: string): Promise<void> {
  await del(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/new-usual`);
}
