import { readdirSync, readFileSync, statSync } from "node:fs";
import path from "node:path";
import ts from "typescript";
import { describe, expect, it } from "vitest";

// 谁能用谁：页面 app/ 用部件 ui/，两者都用下面的 lib、api、queries、i18n、types、hooks、store 等，反过来不行，只用类型也不行。
// 下面的一旦用了 ui 或 app，改一个部件就会牵到取数与换算，单测一个纯函数也要把组件带进来。
//
// 检查 src 下除 ui、app 以外的每个文件夹（新添的也算）：import、export from、import()、类型里的 import("…") 都算。不含测试。

const SRC_ROOT = path.resolve(__dirname, "..");
const UPPER = ["app", "ui"];

function sourceFiles(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const full = path.join(dir, name);
    if (statSync(full).isDirectory()) return sourceFiles(full);
    return /\.(ts|tsx)$/.test(name) && !/\.test\.tsx?$/.test(name) ? [full] : [];
  });
}

/** 一个文件引用了哪些模块：原样的写法，一处一个 */
function importedModules(fileName: string, text: string): string[] {
  const source = ts.createSourceFile(fileName, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const found: string[] = [];
  const add = (node: ts.Node | undefined) => {
    if (node && ts.isStringLiteralLike(node)) found.push(node.text);
  };
  const visit = (node: ts.Node) => {
    if (ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) add(node.moduleSpecifier);
    if (ts.isCallExpression(node) && node.expression.kind === ts.SyntaxKind.ImportKeyword) add(node.arguments[0]);
    if (ts.isImportTypeNode(node) && ts.isLiteralTypeNode(node.argument)) add(node.argument.literal);
    ts.forEachChild(node, visit);
  };
  visit(source);
  return found;
}

/** 引用的是 src 下面的哪个文件夹；引用的是外面的库时为空。file 从 src 写起，如 lib/format/time.ts */
function folderOf(file: string, module: string): string {
  const target = module.startsWith("@/") ? module.slice(2) : module.startsWith(".") ? path.posix.join(path.posix.dirname(file), module) : "";
  return target.split("/")[0];
}

/** 一个文件里反着用的写法，每条写清怎么办（空数组 = 合规） */
export function upwardImports(file: string, text: string): string[] {
  return importedModules(file, text)
    .filter((module) => UPPER.includes(folderOf(file, module)))
    .map((module) => `${file} 用了 ${module}：${file.split("/")[0]} 在 ${folderOf(file, module)} 下面，不能反过来用。要用的是纯函数就挪到 lib，是类型就挪到 types；离不开组件的，把这个文件挪到用它的那一边`);
}

describe("lib、api、queries、i18n 等不反过来用 ui、app", () => {
  it("守卫本身认得出每一种写法", () => {
    const reported = (text: string, file = "lib/incident/a.ts") => upwardImports(file, text).map((v) => v.split("：")[0]);
    expect(reported('import { fill } from "@/ui/states/collection";')).toEqual(["lib/incident/a.ts 用了 @/ui/states/collection"]);
    expect(reported('import type { Tone } from "@/ui/primitives/basic";')).toHaveLength(1);
    expect(reported('export { Dot } from "@/ui/primitives/basic";')).toHaveLength(1);
    expect(reported('const page = () => import("@/app/providers");')).toHaveLength(1);
    expect(reported('type Tone = import("@/ui/primitives/basic").Tone;')).toHaveLength(1);
    expect(reported('import { Dot } from "../../ui/primitives/basic";')).toHaveLength(1);
    expect(reported('import { Dot } from "../ui/primitives/basic";')).toEqual([]); // lib/ui/…，不是 src/ui
    expect(reported('import { uiCommonZh } from "@/i18n/locales/ui-common-zh";\nimport ui from "ui";\nexport const a = "@/ui/a";')).toEqual([]);
  });

  it("没有反过来用的", () => {
    const folders = readdirSync(SRC_ROOT).filter((name) => !UPPER.includes(name) && statSync(path.join(SRC_ROOT, name)).isDirectory());
    expect(folders).toEqual(expect.arrayContaining(["api", "i18n", "lib", "queries"]));
    const files = folders.flatMap((folder) => sourceFiles(path.join(SRC_ROOT, folder)));
    expect(files.length).toBeGreaterThan(400); // 目录走错时什么都查不到，也就什么都不报
    expect(files.flatMap((file) => upwardImports(path.relative(SRC_ROOT, file).split(path.sep).join("/"), readFileSync(file, "utf8")))).toEqual([]);
  }, 30_000);
});
