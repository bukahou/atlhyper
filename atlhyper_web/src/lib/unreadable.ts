/**
 * 画不出来的块：收到的内容和这一版网页对不上。网页与主控是一起发的，对不上的是开着没刷新的网页：
 * 主控换了新版而它还是旧的，或主控退回旧版而它是新的（下文说的「旧版主控」就是这种）。
 * 每一块出错时在这里登记一个「再试」，恢复或离开时注销；有没有还画不出来的由 hooks/useUnreadableRecovery 看着。
 */
type Retry = () => void;

/** 取数时就看得出回应不是这一版认得的样子 */
export class UnreadableResponse extends Error {}

/**
 * 回应里的列表：后端没给这一项 = 回应和这一版对不上，按没取到处理（⛔ 不当成「没有」）；null 是 Go 的空切片，照空列表算。
 * 这一版才加的列表、旧版主控本来就没有的，不用它，在用的地方写明旧版怎么办。
 */
export function listField<T>(value: T[] | null | undefined): T[] {
  if (value === undefined) throw new UnreadableResponse("the response has no list");
  return value ?? [];
}

/** 规格里一直都给的项（可有可无的不算：空的时候整项不给，列进去会把「没有」当成没取到） */
type AlwaysGiven<T> = { [K in keyof T]-?: object extends Pick<T, K> ? never : K }[keyof T];

/**
 * 画一块离不开的几项都在，才算取到了；缺一项就按没取到处理：那几块各写没取到、别的块照常，⛔ 不当成「没有」。
 * 只列一直都有的项；后来才加、旧版主控没有的，在用的地方写明旧版怎么办。
 */
export function withFields<T extends object>(data: T | null | undefined, ...fields: AlwaysGiven<T>[]): T {
  if (!data || fields.some((f) => data[f] === undefined)) throw new UnreadableResponse("the response lacks a required field");
  return data;
}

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
