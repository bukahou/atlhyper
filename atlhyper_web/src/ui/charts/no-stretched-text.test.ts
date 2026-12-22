/**
 * 不等比拉伸的图（preserveAspectRatio="none"）里不能画字：横着拉开或压扁时字跟着变形。
 * 要画字的图按量到的实际宽度画（useMeasuredWidth），一个单位就是一个像素。
 */
import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";
import ts from "typescript";
import { describe, expect, it } from "vitest";

const SRC = path.resolve(__dirname, "../..");

/** 拉伸着画、里面又有字的 svg 个数 */
export function stretchedTextCount(fileName: string, text: string): number {
  const source = ts.createSourceFile(fileName, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  let count = 0;
  const hasText = (node: ts.Node): boolean =>
    ((ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) && node.tagName.getText(source) === "text") || (ts.forEachChild(node, (c) => hasText(c) || undefined) ?? false);
  const visit = (node: ts.Node) => {
    if (ts.isJsxElement(node) && node.openingElement.tagName.getText(source) === "svg") {
      const stretched = node.openingElement.attributes.properties.some((p) => ts.isJsxAttribute(p) && p.name.getText(source) === "preserveAspectRatio" && /none/.test(p.initializer?.getText(source) ?? ""));
      if (stretched && hasText(node)) count++;
    }
    ts.forEachChild(node, visit);
  };
  visit(source);
  return count;
}

describe("拉伸的图里没有字", () => {
  it("认得出拉伸着画字的图；只画线的不算", () => {
    expect(stretchedTextCount("x.tsx", `<svg preserveAspectRatio="none"><g>{[1].map((i) => <text key={i}>a</text>)}</g></svg>`)).toBe(1);
    expect(stretchedTextCount("x.tsx", `<svg preserveAspectRatio="none"><path d="" /></svg>`)).toBe(0);
    expect(stretchedTextCount("x.tsx", `<svg><text>a</text></svg>`)).toBe(0);
  });

  it("全站一个都没有", () => {
    const files = readdirSync(SRC, { recursive: true, encoding: "utf8" }).filter((f) => f.endsWith(".tsx"));
    expect(files.length).toBeGreaterThan(100);
    expect(files.filter((f) => stretchedTextCount(f, readFileSync(path.join(SRC, f), "utf8")) > 0)).toEqual([]);
  });
});
