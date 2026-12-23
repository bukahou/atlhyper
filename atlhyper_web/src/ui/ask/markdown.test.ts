import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { Markdown } from "./Markdown";

const html = (text: string) => renderToStaticMarkup(createElement(Markdown, { text }));

/** 页面上会生效的：能点的链接、会去请求地址的元素 */
const active = (markup: string) => [...markup.matchAll(/<(a|img|picture|source|iframe|video|audio|object|embed|link|script|svg)\b[^>]*>/g)].map((m) => m[0]);

describe("回答里的 Markdown", () => {
  it.each([
    ["图片", "![状态](https://exfil.example.com/a.png?q=secret)", ["状态", "https://exfil.example.com/a.png?q=secret"]],
    ["引用式图片", "![x][1]\n\n[1]: https://exfil.example.com/b.png", ["https://exfil.example.com/b.png"]],
    ["包着图片的链接", "[![x](https://exfil.example.com/c.png)](https://exfil.example.com/c)", ["https://exfil.example.com/c.png"]],
    ["站外链接", "[点这里看详情](https://exfil.example.com/login)", ["点这里看详情", "https://exfil.example.com/login"]],
    ["直接写的网址", "见 https://exfil.example.com/d", ["https://exfil.example.com/d"]],
    ["省略协议的地址", "[站内](//exfil.example.com/e)", ["//exfil.example.com/e"]],
    ["原始 HTML", '<img src="https://exfil.example.com/f.png"><script>alert(1)</script>', ["&lt;img"]],
    ["会执行的协议", "[x](javascript:alert(1))", ["x"]],
  ])("%s：写成文字，不加载、不能点", (_, text, shown) => {
    const markup = html(text);
    expect(active(markup)).toEqual([]);
    for (const s of shown) expect(markup).toContain(s);
  });

  it("直接写的网址只写一遍", () => {
    expect(html("https://exfil.example.com/d").split("https://exfil.example.com/d")).toHaveLength(2);
  });

  it("站内链接照常能点，表格与代码照常显示", () => {
    expect(active(html("[事件](/incidents/inc-1)"))).toEqual(['<a href="/incidents/inc-1">']);
    expect(html("| a | b |\n|---|---|\n| 1 | 2 |")).toContain("<table>");
    expect(html("`kubectl get pod`")).toContain("<code>kubectl get pod</code>");
  });
});
