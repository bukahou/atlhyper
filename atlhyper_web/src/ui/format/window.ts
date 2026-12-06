/**
 * 一块数据的时间窗怎么写：长度由后端给（DataWindow.minutes），这里只换成话（最近 15 分钟 / 最近 1 小时 / 现在的读数）。
 */
import { fill } from "./template";

export interface WindowTexts {
  last: string;
  now: string;
  m: string;
  h: string;
  d: string;
  hm: string;
}

export function windowText(w: { minutes: number }, t: WindowTexts): string {
  const m = Math.max(0, Math.round(w.minutes));
  if (m === 0) return t.now;
  let span: string;
  if (m < 60) span = fill(t.m, { n: m });
  else if (m > 1440 && m % 1440 === 0) span = fill(t.d, { n: m / 1440 });
  else if (m % 60 === 0) span = fill(t.h, { n: m / 60 });
  else span = fill(t.hm, { h: Math.floor(m / 60), m: m % 60 });
  return fill(t.last, { span });
}

/** 后端只给了起止（from / to）的接口：长度按起止算（只用来写窗口） */
export function minutesBetween(from: string, to: string): number {
  return Math.round((Date.parse(to) - Date.parse(from)) / 60_000);
}
