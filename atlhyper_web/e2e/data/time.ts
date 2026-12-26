/** 固定的「现在」：浏览器的时钟与全部假数据都按它算，结果不随运行那天变。周一 12:00（Asia/Tokyo） */
export const NOW = "2027-02-01T03:00:00Z";
export const TIME_ZONE = "Asia/Tokyo";

const nowMs = Date.parse(NOW);

export const MINUTE = 60;
export const HOUR = 60 * MINUTE;
export const DAY = 24 * HOUR;

/** 多少秒以前（负数 = 以后） */
export const ago = (seconds: number): string => new Date(nowMs - seconds * 1000).toISOString().replace(".000Z", "Z");

/** 到现在为止的 count 个点，每 step 秒一个 */
export const timeline = (count: number, step: number, map: (i: number) => number) =>
  Array.from({ length: count }, (_, i) => ({ at: ago((count - 1 - i) * step), value: map(i) }));

/** 起伏的曲线：以 base 为中心、上下 swing，不用随机数 */
export const wave = (count: number, base: number, swing: number): number[] =>
  Array.from({ length: count }, (_, i) => Number((base + swing * Math.sin(i * 0.7)).toFixed(3)));

/** 前面平稳、从 from 格起升到 high 的曲线 */
export const rise = (count: number, base: number, high: number, from: number): number[] => wave(count, base, base * 0.08).map((v, i) => (i < from ? v : Number((high + (i % 3) * base * 0.05).toFixed(3))));

export const lastHour = { minutes: 60, from: ago(HOUR), to: NOW };
export const lastDay = { minutes: 1440, from: ago(DAY), to: NOW };
