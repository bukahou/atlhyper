/**
 * 前端源文件不超过 300 行；已经超过的记在 OVERSIZED 里，只许变短。
 *
 * 检查 src 与 scripts 下的代码与样式，不含测试与生成的文件。Go 的同一条规则在 tools/filelimit。
 */
import { readdirSync, readFileSync, statSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import { OVERSIZED } from "./file-length-oversized";

const WEB_ROOT = path.resolve(__dirname, "..");
const DIRS = ["src", "scripts"];
const MAX_LINES = 300;
const GENERATED = new Set(["src/types/api.gen.ts"]);

const isChecked = (file: string) =>
  /\.(ts|tsx|mjs|css)$/.test(file) && !/\.test\.tsx?$/.test(file) && !GENERATED.has(file);

function filesUnder(dir: string): string[] {
  return readdirSync(path.join(WEB_ROOT, dir)).flatMap((name) => {
    const file = `${dir}/${name}`;
    return statSync(path.join(WEB_ROOT, file)).isDirectory() ? filesUnder(file) : [file];
  });
}

/** 行数，与 wc -l 相同 */
const lineCount = (text: string) => text.split("\n").length - 1;

/** 哪些文件不合规则，每条写清怎么办。lines 是现在的行数，recorded 是名单 */
export function violations(lines: Record<string, number>, recorded: Record<string, number>): string[] {
  const found = Object.entries(lines).flatMap(([file, n]) => {
    const was = recorded[file];
    if (was === undefined) {
      return n > MAX_LINES
        ? [`${file} 有 ${n} 行，超过 ${MAX_LINES}：按职责拆成几个文件；一件事本身就这么长、硬拆反而难读的，在 file-length-oversized.ts 里加一行并在提交信息里说明理由`]
        : [];
    }
    if (n > was) {
      return [`${file} 有 ${n} 行，比名单里记的 ${was} 行长：把新加的写进别的文件，或趁这次拆开；确实要变长的，改名单里的数并在提交信息里说明理由`];
    }
    return n <= MAX_LINES ? [`${file} 现在 ${n} 行，已经不超过 ${MAX_LINES}：从 file-length-oversized.ts 里删掉这一行`] : [];
  });
  const gone = Object.keys(recorded)
    .filter((file) => !(file in lines))
    .map((file) => `${file} 已经没有了：从 file-length-oversized.ts 里删掉这一行`);
  return [...found, ...gone].sort();
}

describe("前端源文件不超过 300 行", () => {
  it("守卫本身认得出每一种情况", () => {
    const recorded = { "old.ts": 500 };
    expect(violations({ "old.ts": 499, "a.ts": 300 }, recorded)).toEqual([]);
    expect(violations({ "old.ts": 500, "a.ts": 301 }, recorded)).toEqual([expect.stringMatching(/^a\.ts 有 301 行，超过 300/)]);
    expect(violations({ "old.ts": 501 }, recorded)).toEqual([expect.stringMatching(/^old\.ts 有 501 行，比名单里记的 500 行长/)]);
    expect(violations({ "old.ts": 300 }, recorded)).toEqual([expect.stringMatching(/^old\.ts 现在 300 行/)]);
    expect(violations({}, recorded)).toEqual([expect.stringMatching(/^old\.ts 已经没有了/)]);
    expect(lineCount("a\nb\n")).toBe(2);
    expect(["src/a.ts", "src/a.css", "src/a.test.ts", "src/types/api.gen.ts"].filter(isChecked)).toEqual(["src/a.ts", "src/a.css"]);
  });

  it("src 与 scripts 下没有新的超长文件，名单里的没有变长", () => {
    const files = DIRS.flatMap(filesUnder).filter(isChecked);
    expect(files.length).toBeGreaterThan(300); // 目录走错时什么都查不到，也就什么都不报
    const lines = Object.fromEntries(files.map((file) => [file, lineCount(readFileSync(path.join(WEB_ROOT, file), "utf8"))]));
    expect(violations(lines, OVERSIZED)).toEqual([]);
  });
});
