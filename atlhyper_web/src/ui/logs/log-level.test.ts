/**
 * 日志级别的配色只按后端给的级别类别（level）取，一处定义；页面不再各自认 ERROR / SEVERE / WARNING 这些原值。
 */
import { readFileSync, readdirSync, statSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import { logLevelTone } from "./log-level";

const SRC = path.resolve(__dirname, "../..");

function sourceFiles(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const p = path.join(dir, name);
    if (statSync(p).isDirectory()) return sourceFiles(p);
    return /\.(ts|tsx)$/.test(name) && !/\.test\.tsx?$/.test(name) && !name.endsWith(".gen.ts") ? [p] : [];
  });
}

describe("日志级别配色", () => {
  it("按级别类别取色", () => {
    expect(logLevelTone("error")).toBe("crit");
    expect(logLevelTone("warn")).toBe("warn");
    expect(logLevelTone("info")).toBe("");
    expect(logLevelTone("other")).toBe("");
  });

  it("页面里没有另写的 severity 原值 → 颜色表", () => {
    // 日志原值（ERROR、SEVERE、WARN、WARNING 等大写）配色的写法：对象字面量的键，或拿 severity 和大写原值比较
    const pattern = /\b(SEVERE|WARNING)\s*:|\.severity\s*===?\s*"[A-Z]/;
    const files = sourceFiles(SRC);
    expect(files.length).toBeGreaterThan(900); // 目录走错时什么都查不到，也就什么都不报
    const hits = files
      .filter((f) => pattern.test(readFileSync(f, "utf8")))
      .map((f) => path.relative(SRC, f));
    expect(hits).toEqual([]);
  });
});
