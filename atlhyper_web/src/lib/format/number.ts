/**
 * 数字的显示写法（只做显示）：大数写成 1.2K / 3.4M / 5B，小于一千原样带千分位；字节数写成 KiB / MiB / GiB。
 */
import { fillCount } from "./template";

const UNITS: [number, string][] = [
  [1e9, "B"],
  [1e6, "M"],
  [1e3, "K"],
];

export function compactNumber(n: number): string {
  const abs = Math.abs(n);
  for (const [size, unit] of UNITS) {
    if (abs >= size) {
      const v = n / size;
      return `${Number(v.toFixed(Math.abs(v) >= 100 ? 0 : 1))}${unit}`;
    }
  }
  return grouped(n);
}

/** 千分位：12,345 */
export function grouped(n: number): string {
  return n.toLocaleString("en-US");
}

/** 一组数里最长的那个带千分位有几个字：一整列按它留宽，几行的数上下对齐又都写得全 */
export function longestNumber(values: number[]): number {
  return Math.max(1, ...values.map((n) => grouped(n).length));
}

/**
 * 毫秒、每秒请求数显示出来的最小一格（取整到毫秒、一位小数）：有但不到半格的值四舍五入会写成 0，
 * 改写「<1」「<0.1」；「平时不到 1 毫秒 / 0.1/秒」也用这一格
 */
export const MS_STEP = 1;
export const RPS_STEP = 0.1;

/** 有但小到显示不出来的毫秒数（写「<1 毫秒」） */
export function msTiny(ms: number): boolean {
  return ms > 0 && ms < MS_STEP / 2;
}

/** 有但小到显示不出来的每秒请求数（写「<0.1/秒」） */
export function rpsTiny(rps: number): boolean {
  return rps > 0 && rps < RPS_STEP / 2;
}

/** 百分比的数（不带百分号）：取 digits 位小数；有但取整会成 0 的留两位有效数字，再小写「<0.001」，不写成 0 */
export function percentText(pct: number, digits = 1): string {
  const rounded = Number(pct.toFixed(digits));
  if (rounded !== 0 || pct <= 0) return String(rounded);
  return pct < 0.001 ? "<0.001" : String(Number(pct.toPrecision(2)));
}

/** 毫秒：不到 1 秒写「286 毫秒」，有但不到 1 毫秒写「<1 毫秒」（不写成 0），否则「1.82 秒」（单位文字由调用方按语言给） */
export function msText(ms: number, u: { ms: string; s: string }): string {
  if (msTiny(ms)) return fillCount(u.ms, `<${MS_STEP}`);
  if (ms < 1000) return fillCount(u.ms, Math.round(ms));
  return fillCount(u.s, Number((ms / 1000).toFixed(ms < 10000 ? 2 : 1)));
}

/** 每秒请求数：小于 10 保留一位小数，有请求但不到 0.1 写「<0.1」（不写成 0，免得看成没有流量），大数写成 1.2K */
export function rpsText(rps: number, perSec: string): string {
  const n = rpsTiny(rps) ? `<${RPS_STEP}` : rps >= 1000 ? compactNumber(rps) : rps < 10 ? String(Number(rps.toFixed(1))) : String(Math.round(rps));
  return fillCount(perSec, n);
}

/** 毫核 → 核数（文案里带「核」）：不到 1 核保留三位，否则两位，去掉多余的 0 */
export function coresFromMilli(milli: number): string {
  const cores = milli < 1000 ? Math.round(milli) / 1000 : Math.round(milli / 10) / 100;
  return String(cores);
}

/** 字节 → 给人看的写法：按 1024 进位，单位写 KiB / MiB / GiB（与 K8s 的 Mi / Gi 同一个东西；后端的 convert.BytesText 同一套写法） */
export function formatBytes(bytes: number, decimals = 2): string {
  if (bytes === 0) return "0 B";
  const k = 1024;
  const dm = decimals < 0 ? 0 : decimals;
  const sizes = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
  const i = Math.min(Math.max(Math.floor(Math.log(Math.abs(bytes)) / Math.log(k)), 0), sizes.length - 1);
  return parseFloat((bytes / Math.pow(k, i)).toFixed(dm)) + " " + sizes[i];
}
