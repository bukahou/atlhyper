/**
 * 新旧界面的引用边界：切换时整组删除旧界面，删掉的东西新界面不能用到。
 *
 * 1. 从新界面的每个文件出发，沿 import 一路走下去（含经过共用层的间接引用），走不到旧界面专用的文件；
 * 2. 旧界面的文件不引用新界面（并行期间改新界面不会牵动旧页面）。
 *
 * 旧界面专用 = 切换时整组删除的范围；共用层（api、queries、lib、hooks、store、types、i18n、mock 等）两边都可以用。
 */
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import path from "node:path";
import ts from "typescript";
import { describe, expect, it } from "vitest";

const SRC = path.resolve(__dirname, "..");
const at = (...parts: string[]) => path.join(SRC, ...parts);

const NEW_SIDE = [at("ui"), at("app", "(next)"), at("app", "global-not-found.tsx")];
const OLD_ONLY = [
  at("components"),
  at("app", "(classic)"),
  at("datasource"),
  at("theme"),
  at("styles"),
  at("config", "data-source.ts"),
  at("hooks", "useEChart.ts"),
  at("lib", "chart-theme.ts"),
];

const within = (roots: string[], file: string) => roots.some((r) => file === r || file.startsWith(r + path.sep));
export const isNewSide = (file: string) => within(NEW_SIDE, file);
export const isOldOnly = (file: string) => within(OLD_ONLY, file);

function files(entry: string): string[] {
  if (!existsSync(entry)) return [];
  if (!statSync(entry).isDirectory()) return /\.(ts|tsx)$/.test(entry) ? [entry] : [];
  return readdirSync(entry).flatMap((name) => files(path.join(entry, name)));
}

/** 文件里所有模块引用：import / export ... from / import()，含只引类型的 */
export function importSpecifiers(fileName: string, text: string): string[] {
  const source = ts.createSourceFile(fileName, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const found: string[] = [];
  const visit = (node: ts.Node) => {
    if ((ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) && node.moduleSpecifier && ts.isStringLiteral(node.moduleSpecifier)) {
      found.push(node.moduleSpecifier.text);
    }
    if (ts.isCallExpression(node) && node.expression.kind === ts.SyntaxKind.ImportKeyword && node.arguments[0] && ts.isStringLiteral(node.arguments[0])) {
      found.push(node.arguments[0].text);
    }
    ts.forEachChild(node, visit);
  };
  visit(source);
  return found;
}

/** 把引用解析成 src 下的文件路径；第三方包返回 null */
export function resolveImport(fromFile: string, spec: string): string | null {
  let base: string;
  if (spec.startsWith("@/")) base = at(spec.slice(2));
  else if (spec.startsWith(".")) base = path.resolve(path.dirname(fromFile), spec);
  else return null;
  const candidates = [base, `${base}.ts`, `${base}.tsx`, path.join(base, "index.ts"), path.join(base, "index.tsx")];
  return candidates.find((c) => existsSync(c) && statSync(c).isFile()) ?? base;
}

const importsOf = (file: string) =>
  importSpecifiers(file, readFileSync(file, "utf8"))
    .map((spec) => resolveImport(file, spec))
    .filter((target): target is string => target !== null);

const rel = (f: string) => path.relative(SRC, f);

/**
 * 从新界面出发（沿 import 一路走下去）能走到的文件里，指向旧界面专用文件的每一条引用「来源 → 目标」
 */
function oldOnlyEdgesReachableFromNew(): string[] {
  const seen = new Set<string>(NEW_SIDE.flatMap(files));
  const queue = [...seen];
  const edges = new Set<string>();
  while (queue.length > 0) {
    const file = queue.shift()!;
    for (const target of importsOf(file)) {
      if (isOldOnly(target)) {
        edges.add(`${rel(file)} → ${rel(target)}`);
        continue;
      }
      if (seen.has(target) || !/\.(ts|tsx)$/.test(target) || !existsSync(target)) continue;
      seen.add(target);
      queue.push(target);
    }
  }
  return [...edges].sort();
}

/**
 * 已知欠账：共用的查询工厂还经过旧界面的数据源层（datasource/ 与模块级演示开关 config/data-source）。
 * 只许减少：各期做到对应领域时改成直接调 api/，从这里划掉；切换删旧前必须清空。
 * 新增一条（新界面又间接用到了旧界面专用的东西）测试就失败；已经还掉的没划掉，测试也失败。
 */
const KNOWN_DEBT = new Set<string>([
  "queries/availability.ts → config/data-source.ts",
  "queries/github.ts → config/data-source.ts",
  "queries/github.ts → datasource/github.ts",
  "queries/keys-management.ts → config/data-source.ts",
  "queries/keys.ts → config/data-source.ts",
  "queries/observe-freshness.ts → config/data-source.ts",
  "queries/observe-freshness.ts → datasource/metrics.ts",
]);

describe("新旧界面的引用边界", () => {
  it("守卫本身认得出各种写法的引用", () => {
    const text = [
      `import { A } from "@/components/common/Modal";`,
      `import type { B } from "../../datasource/slo";`,
      `export { C } from "@/lib/format";`,
      `const D = () => import("@/theme/context");`,
      `import React from "react";`,
    ].join("\n");
    expect(importSpecifiers("x.tsx", text)).toEqual([
      "@/components/common/Modal",
      "../../datasource/slo",
      "@/lib/format",
      "@/theme/context",
      "react",
    ]);
    const from = at("ui", "states", "x.tsx");
    expect(isOldOnly(resolveImport(from, "@/components/common/Modal")!)).toBe(true);
    expect(isOldOnly(resolveImport(from, "../../datasource/slo")!)).toBe(true);
    expect(isOldOnly(resolveImport(from, "@/lib/chart-theme")!)).toBe(true);
    expect(isOldOnly(resolveImport(from, "@/lib/format")!)).toBe(false);
    expect(resolveImport(from, "react")).toBeNull();
    expect(isNewSide(resolveImport(at("components", "x.tsx"), "@/ui/paths")!)).toBe(true);
  });

  it("从新界面出发（含经过共用层）走不到旧界面专用的文件，已知欠账除外", () => {
    const edges = oldOnlyEdgesReachableFromNew();
    expect(edges.filter((e) => !KNOWN_DEBT.has(e))).toEqual([]);
    expect([...KNOWN_DEBT].filter((e) => !edges.includes(e))).toEqual([]);
  });

  it("旧界面的文件不引用新界面", () => {
    const offenders = OLD_ONLY.flatMap(files).flatMap((file) =>
      importsOf(file)
        .filter(isNewSide)
        .map((target) => `${path.relative(SRC, file)} → ${path.relative(SRC, target)}`),
    );
    expect(offenders).toEqual([]);
  });
});
