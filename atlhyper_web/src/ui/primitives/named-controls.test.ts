/**
 * 看得出是做什么的：只有图标的按钮要有悬停说明；单独摆在那里的开关旁边要有字。
 */
import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import ts from "typescript";
import { describe, expect, it } from "vitest";
import { SwitchField } from "./basic";

const SRC = path.resolve(__dirname, "../..");
const BUTTONS = ["button", "Btn", "UiLink", "a", "PopoverButton"];

/** 只有图标、又没有 title 的按钮（或链接）所在的行 */
export function iconOnlyWithoutTitle(fileName: string, text: string): number[] {
  const source = ts.createSourceFile(fileName, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const lines: number[] = [];
  const tagOf = (n: ts.JsxOpeningElement | ts.JsxSelfClosingElement) => n.tagName.getText(source);
  const isIcon = (n: ts.Node) => (ts.isJsxSelfClosingElement(n) && ["Icon", "svg"].includes(tagOf(n))) || (ts.isJsxElement(n) && tagOf(n.openingElement) === "svg");
  const visit = (n: ts.Node) => {
    if (ts.isJsxElement(n) && BUTTONS.includes(tagOf(n.openingElement))) {
      const inside = n.children.filter((c) => !(ts.isJsxText(c) && !c.text.trim()));
      const titled = n.openingElement.attributes.properties.some((p) => p.name?.getText(source) === "title");
      if (inside.length > 0 && inside.every(isIcon) && !titled) lines.push(source.getLineAndCharacterOfPosition(n.getStart(source)).line + 1);
    }
    ts.forEachChild(n, visit);
  };
  visit(source);
  return lines;
}

describe("按钮与开关看得出是做什么的", () => {
  it("认得出只有图标、没有说明的按钮", () => {
    expect(iconOnlyWithoutTitle("x.tsx", `<button aria-label="a"><Icon name="x" /></button>`)).toEqual([1]);
    expect(iconOnlyWithoutTitle("x.tsx", `<button title="a"><Icon name="x" /></button>`)).toEqual([]);
    expect(iconOnlyWithoutTitle("x.tsx", `<button><Icon name="x" />保存</button>`)).toEqual([]);
  });

  it("全站只有图标的按钮都有悬停说明", () => {
    const files = readdirSync(SRC, { recursive: true, encoding: "utf8" }).filter((f) => f.endsWith(".tsx"));
    expect(files.length).toBeGreaterThan(300); // 目录走错时什么都查不到，也就什么都不报
    expect(files.flatMap((f) => iconOnlyWithoutTitle(f, readFileSync(path.join(SRC, f), "utf8")).map((line) => `${f}:${line}`))).toEqual([]);
  });

  it("带字的开关：字和开关在同一个 label 里，点字也能切换", () => {
    const html = renderToStaticMarkup(createElement(SwitchField, { on: false, onChange: () => {}, label: "只看没找全的" }));
    expect(html).toMatch(/^<label[^>]*>.*role="switch".*<span>只看没找全的<\/span><\/label>$/);
  });
});
