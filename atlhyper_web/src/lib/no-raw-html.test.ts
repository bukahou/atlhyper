import { readdirSync, readFileSync, statSync } from "node:fs";
import path from "node:path";
import ts from "typescript";
import { describe, expect, it } from "vitest";

// 页面上显示的内容大量来自集群（日志、事件、资源字段、应用上报的名字），按 HTML 渲染任何一段都可能执行脚本。
// 一律交给 React 以文本渲染；确有需要时先在这里讨论，⛔ 不要直接加白名单绕过。
const RAW_HTML_PATTERNS = ["dangerouslySetInnerHTML", "insertAdjacentHTML", "document.write("];

// 代码里的字符串也不拼 HTML 标签：现在没有哪个库只收 HTML 字符串，有标签多半是要拿去当 HTML 用
const HTML_TAG = /<\/?(a|b|br|div|em|i|iframe|img|li|ol|p|script|span|strong|style|svg|table|td|th|tr|ul)(\s[^<>]*)?\/?>/i;

function sourceFiles(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const full = path.join(dir, name);
    if (statSync(full).isDirectory()) return sourceFiles(full);
    return /\.(ts|tsx)$/.test(name) && !name.endsWith(".test.ts") ? [full] : [];
  });
}

/** 返回文件里含 HTML 标签的字符串位置（JSX 不算） */
function htmlStrings(file: string, text: string): string[] {
  const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const hits: string[] = [];
  const visit = (node: ts.Node) => {
    const content = ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)
      ? node.text
      : ts.isTemplateExpression(node)
        ? [node.head.text, ...node.templateSpans.map((span) => span.literal.text)].join("\u0000")
        : "";
    if (HTML_TAG.test(content)) hits.push(`${file}:${source.getLineAndCharacterOfPosition(node.getStart()).line + 1}`);
    ts.forEachChild(node, visit);
  };
  visit(source);
  return hits;
}

describe("前端不以 HTML 渲染内容", () => {
  const srcDir = path.resolve(__dirname, "..");

  it("扫描到了文件", () => {
    expect(sourceFiles(srcDir).length).toBeGreaterThan(900); // 目录走错时什么都查不到，也就什么都不报
  });

  it("src/ 下没有原始 HTML 注入写法", () => {
    const hits = sourceFiles(srcDir).flatMap((file) => {
      const text = readFileSync(file, "utf8");
      return RAW_HTML_PATTERNS.filter((p) => text.includes(p)).map((p) => `${path.relative(srcDir, file)}: ${p}`);
    });
    expect(hits).toEqual([]);
  });

  it("字符串里没有 HTML 标签", () => {
    expect(sourceFiles(srcDir).flatMap((file) => htmlStrings(path.relative(srcDir, file), readFileSync(file, "utf8")))).toEqual([]);
  });

  it("检查装置有效：字符串与模板里的标签会被发现，JSX 不会", () => {
    const sample = [
      "const a = `<div>${x}</div>`;",
      'const b = lines.join("<br/>");',
      "const c = <div className=\"x\">text</div>;",
      'const d = "a < b";',
    ].join("\n");
    expect(htmlStrings("sample.tsx", sample)).toEqual(["sample.tsx:1", "sample.tsx:2"]);
  });
});
