/** 机器上各样读数怎么写：数与单位分开（仪表里数字大、单位小），连着写的用 text */
import { formatBytes } from "@/lib/format/number";

export interface Figure {
  num: string;
  unit: string;
}

const cut = (text: string): Figure => {
  const at = text.lastIndexOf(" ");
  return { num: text.slice(0, at), unit: text.slice(at + 1) };
};

export const percent = (v: number): Figure => ({ num: String(Math.round(v)), unit: "%" });
export const celsius = (v: number): Figure => ({ num: String(Math.round(v)), unit: "°C" });
export const bytesRate = (v: number): Figure => cut(`${formatBytes(Math.round(v), v >= 1024 * 1024 ? 1 : 0)}/s`);

/** 网络按位：b / Kb / Mb / Gb 每秒；整的不带「.0」 */
export function bitsRate(bytesPerSec: number): Figure {
  const bits = bytesPerSec * 8;
  for (const [unit, size] of [["Gb", 1e9], ["Mb", 1e6], ["Kb", 1e3]] as const) {
    if (bits >= size) return { num: (bits / size).toFixed(bits >= size * 10 ? 0 : 1).replace(/\.0$/, ""), unit: `${unit}/s` };
  }
  return { num: String(Math.round(bits)), unit: "b/s" };
}

/** 连着写：百分号贴着数，别的隔一格 */
export const figureText = (f: Figure) => (f.unit === "%" ? `${f.num}%` : `${f.num} ${f.unit}`);
