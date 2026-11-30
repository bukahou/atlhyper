/**
 * 新界面的页面地址只能来自 ui/paths.ts：切换到正式地址时只改一处（UI_BASE），不漏改。
 *
 * 检查 src/ui 与 src/app/(next) 下：href、router.push / replace、redirect 的字符串参数不能以 / 开头。
 */
import { readdirSync, readFileSync, statSync } from "node:fs";
import path from "node:path";
import ts from "typescript";
import { describe, expect, it } from "vitest";

const SRC = path.resolve(__dirname, "..");
const DIRS = [path.join(SRC, "ui"), path.join(SRC, "app", "(next)")];
const ALLOWED = new Set([path.join(SRC, "ui", "paths.ts")]);

function files(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const full = path.join(dir, name);
    if (statSync(full).isDirectory()) return files(full);
    return /\.(ts|tsx)$/.test(name) && !/\.test\.tsx?$/.test(name) ? [full] : [];
  });
}

const isPathLiteral = (n: ts.Node) => (ts.isStringLiteral(n) || ts.isNoSubstitutionTemplateLiteral(n)) && n.text.startsWith("/");

export function hardcodedPaths(fileName: string, text: string): string[] {
  const source = ts.createSourceFile(fileName, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const found: string[] = [];
  const visit = (node: ts.Node) => {
    if (ts.isJsxAttribute(node) && node.name.getText(source) === "href" && node.initializer) {
      const init = node.initializer;
      const expr = ts.isJsxExpression(init) ? init.expression : init;
      if (expr && isPathLiteral(expr)) found.push(`href=${expr.getText(source)}`);
    }
    if (ts.isCallExpression(node)) {
      const callee = node.expression.getText(source);
      if (/(^|\.)(push|replace|redirect)$/.test(callee) && node.arguments[0] && isPathLiteral(node.arguments[0])) {
        found.push(`${callee}(${node.arguments[0].getText(source)})`);
      }
    }
    ts.forEachChild(node, visit);
  };
  visit(source);
  return found;
}

describe("新界面的地址只来自 ui/paths.ts", () => {
  it("守卫本身认得出写死的地址", () => {
    expect(hardcodedPaths("x.tsx", `const a = <a href="/next/settings">x</a>; router.push("/overview");`)).toEqual([
      `href="/next/settings"`,
      `router.push("/overview")`,
    ]);
    expect(hardcodedPaths("x.tsx", `const a = <a href={paths.settings()}>x</a>;`)).toEqual([]);
  });

  it("src/ui 与 src/app/(next) 里没有写死的地址", () => {
    const offenders = DIRS.flatMap(files)
      .filter((f) => !ALLOWED.has(f))
      .flatMap((f) => hardcodedPaths(f, readFileSync(f, "utf8")).map((v) => `${path.relative(SRC, f)}: ${v}`));
    expect(offenders).toEqual([]);
  });
});
