/**
 * 画不出来的块：收到的内容和这一版网页对不上（主控换了新版而网页还是旧的，或反过来）。
 * 每一块出错时在这里登记一个「再试」，恢复或离开时注销；有没有还画不出来的由 hooks/useUnreadableRecovery 看着。
 */
type Retry = () => void;

/** 取数时就看得出回应不是这一版认得的样子 */
export class UnreadableResponse extends Error {}

/** 取到了却读不了：回应的样子不对，或整理回应时缺了东西（请求失败的错误不是这两种） */
export const isUnreadable = (error: unknown): boolean => error instanceof UnreadableResponse || error instanceof TypeError;

const broken = new Set<Retry>();
const listeners = new Set<() => void>();

/** 登记一块画不出来的；返回注销 */
export function reportUnreadable(retry: Retry): () => void {
  broken.add(retry);
  for (const fn of listeners) fn();
  return () => void broken.delete(retry);
}

export const hasUnreadable = (): boolean => broken.size > 0;

/** 每一块各再试一次 */
export function retryUnreadable(): void {
  for (const retry of [...broken]) retry();
}

/** 有新的一块画不出来时叫一声；返回取消 */
export function onUnreadable(fn: () => void): () => void {
  listeners.add(fn);
  return () => void listeners.delete(fn);
}
