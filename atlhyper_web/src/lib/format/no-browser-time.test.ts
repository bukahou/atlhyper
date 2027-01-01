/**
 * 时刻只用 lib/format/time.ts 的写法：浏览器自己的写法随语言与系统变（「2026/1/5 14:20:00」「1/5/2026, 2:20:00 PM」），
 * 同一页上两种写法对不上。
 */
import { readdirSync, readFileSync, statSync } from "node:fs";
import path from "node:path";
import { expect, it } from "vitest";

const SRC = path.resolve(__dirname, "../..");
const BROWSER_OWN = /\.toLocale(Time|Date)String\(|new Date\([^()]*\)\.toLocaleString\(/;

const files = (dir: string): string[] =>
  readdirSync(dir).flatMap((name) => {
    const full = path.join(dir, name);
    if (statSync(full).isDirectory()) return files(full);
    return /\.tsx?$/.test(name) && !/\.test\.tsx?$/.test(name) ? [full] : [];
  });

it("认得出浏览器自己的写法", () => {
  expect(BROWSER_OWN.test('title={new Date(b.from).toLocaleString()}')).toBe(true);
  expect(BROWSER_OWN.test('new Date(e.at).toLocaleTimeString([], { hour12: false })')).toBe(true);
  expect(BROWSER_OWN.test('n.toLocaleString("en-US")')).toBe(false);
});

it("页面上的时刻不用浏览器自己的写法", () => {
  expect(files(SRC).filter((f) => BROWSER_OWN.test(readFileSync(f, "utf8"))).map((f) => path.relative(SRC, f))).toEqual([]);
});
