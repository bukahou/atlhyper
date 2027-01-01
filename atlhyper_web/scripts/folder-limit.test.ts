/**
 * 前端的文件夹：
 *
 * - 一个文件夹里平铺的文件不超过 30 个，不算测试。超过的记在 CROWDED 里，每行写明为什么不拆
 * - 从 atlhyper_web 往下不超过 4 层（src/a/b/c 是 4 层）。src/app 下的文件夹跟着页面的网址走，不算。超过的记在 DEEP 里，每行写明理由
 *
 * 只看 src、scripts、e2e 下的代码与样式。Go 的同两条规则在 tools/folderlimit。
 */
import { readdirSync, statSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import { CROWDED, DEEP } from "./folder-limit-exceptions";

const WEB_ROOT = path.resolve(__dirname, "..");
const DIRS = ["src", "scripts", "e2e"];
const TABLE_FILE = "scripts/folder-limit-exceptions.ts";

const isCode = (file: string) => /\.(ts|tsx|mjs|css)$/.test(file);
const isTest = (file: string) => /\.(test|spec)\.tsx?$/.test(file);
const byRoute = (folder: string) => folder === "src/app" || folder.startsWith("src/app/");

/** 一条规则：量出来的数最多是多少、记在哪张名单里、报错时怎么说 */
interface Limit {
  max: number;
  table: string;
  now: (n: number) => string;
  fix: string;
}

const FLAT: Limit = {
  max: 30,
  table: "CROWDED",
  now: (n) => `平铺了 ${n} 个文件（不算测试）`,
  fix: `把做同一件事的几个挪进子文件夹；每个文件一种东西、分开反而难找的，在 ${TABLE_FILE} 的 CROWDED 里加一行，写明为什么不拆`,
};

const DEPTH: Limit = {
  max: 4,
  table: "DEEP",
  now: (n) => `在第 ${n} 层`,
  fix: `挪到上面一层，或去掉中间只装着一个文件夹的那一层；离不开的，在 ${TABLE_FILE} 的 DEEP 里加一行，写明理由`,
};

/** 哪些文件夹不合规则，每条写清怎么办。measured 是现在量到的数，reasons 是名单：文件夹 → 理由 */
function violations(limit: Limit, measured: Record<string, number>, reasons: Record<string, string>): string[] {
  const over = Object.entries(measured)
    .filter(([folder, n]) => !(folder in reasons) && n > limit.max)
    .map(([folder, n]) => `${folder} ${limit.now(n)}，超过 ${limit.max}：${limit.fix}`);
  const stale = Object.entries(reasons).flatMap(([folder, reason]) => {
    const n = measured[folder];
    if (n === undefined) return [`${folder} 已经没有了：从 ${TABLE_FILE} 的 ${limit.table} 里删掉这一行；是搬走了的，改成新位置`];
    if (n <= limit.max) return [`${folder} 现在${limit.now(n)}，已经不超过 ${limit.max}：从 ${TABLE_FILE} 的 ${limit.table} 里删掉这一行`];
    return reason.trim() ? [] : [`${folder} 在 ${TABLE_FILE} 的 ${limit.table} 里没写理由：写明为什么不拆`];
  });
  return [...over, ...stale].sort();
}

function filesUnder(dir: string): string[] {
  return readdirSync(path.join(WEB_ROOT, dir)).flatMap((name) => {
    const file = `${dir}/${name}`;
    return statSync(path.join(WEB_ROOT, file)).isDirectory() ? filesUnder(file) : [file];
  });
}

/** 每个有代码的文件夹平铺了几个不是测试的文件、在第几层 */
function measure(files: string[]) {
  const flat: Record<string, number> = {};
  const depth: Record<string, number> = {};
  for (const file of files.filter(isCode)) {
    const folder = path.posix.dirname(file);
    if (!byRoute(folder)) depth[folder] = folder.split("/").length;
    if (!isTest(file)) flat[folder] = (flat[folder] ?? 0) + 1;
  }
  return { flat, depth };
}

describe("前端的文件夹不平铺太多、不套太深", () => {
  it("守卫本身认得出每一种情况", () => {
    expect(violations(FLAT, { a: 30, b: 90 }, { b: "一类一个文件" })).toEqual([]);
    expect(violations(FLAT, { a: 31 }, {})).toEqual([expect.stringMatching(/^a 平铺了 31 个文件（不算测试），超过 30：/)]);
    expect(violations(FLAT, { a: 90 }, { a: " " })).toEqual([expect.stringMatching(/^a 在 .* 的 CROWDED 里没写理由/)]);
    expect(violations(FLAT, { a: 30 }, { a: "待拆" })).toEqual([expect.stringMatching(/^a 现在平铺了 30 个文件（不算测试），已经不超过 30/)]);
    expect(violations(FLAT, { b: 3 }, { a: "待拆" })).toEqual([expect.stringMatching(/^a 已经没有了/)]);
    expect(violations(DEPTH, { "src/a/b/c": 4 }, {})).toEqual([]);
    expect(violations(DEPTH, { "src/a/b/c/d": 5 }, {})).toEqual([expect.stringMatching(/^src\/a\/b\/c\/d 在第 5 层，超过 4：/)]);
    expect(measure(["src/a/x.ts", "src/a/x.test.ts", "src/a/y.css", "src/a/z.json", "e2e/p.spec.ts", "src/app/(next)/[id]/_parts/b/C.tsx"])).toEqual({
      flat: { "src/a": 2, "src/app/(next)/[id]/_parts/b": 1 },
      depth: { "src/a": 2, e2e: 1 },
    });
  });

  it("没有新的平铺太多、套太深的，名单里的都还用得着", () => {
    const { flat, depth } = measure(DIRS.flatMap(filesUnder));
    expect(Object.keys(flat).length).toBeGreaterThan(120); // 目录走错时什么都查不到，也就什么都不报
    expect([...violations(FLAT, flat, CROWDED), ...violations(DEPTH, depth, DEEP)]).toEqual([]);
  }, 30_000);
});
