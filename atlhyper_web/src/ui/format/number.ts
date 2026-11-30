/**
 * 数字的显示写法（只做显示）：大数写成 1.2K / 3.4M / 5B，小于一千原样带千分位。
 */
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
