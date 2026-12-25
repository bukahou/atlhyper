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
    ["解析后变成站外的地址", "[点我](/.//exfil.example.com/x?q=secret)", ["点我", "/.//exfil.example.com/x?q=secret"]],
    ["会执行的协议", "[x](javascript:alert(1))", ["x"]],
  ])("%s：写成文字，不加载、不能点", (_, text, shown) => {
    const markup = html(text);
    expect(active(markup)).toEqual([]);
    for (const s of shown) expect(markup).toContain(s);
  });

  it("直接写的网址只写一遍", () => {
    expect(html("https://exfil.example.com/d").split("https://exfil.example.com/d")).toHaveLength(2);
  });

  it.each([
    ["后面紧跟中文", "地址是 http://shop.default.svc:8080/healthz，返回 503", "地址是 http://shop.default.svc:8080/healthz，返回 503"],
    ["后面紧跟日文", "http://shop.default.svc:8080/healthzが503を返す", "http://shop.default.svc:8080/healthzが503を返す"],
    ["没写协议", "见 www.example.com 的说明", "见 www.example.com 的说明"],
    ["邮箱", "联系 alice@example.com 确认", "联系 alice@example.com 确认"],
    ["解不开的转码", "见 http://example.com/%E4%BD ，对吧", "见 http://example.com/%E4%BD ，对吧"],
  ])("直接写的网址只写一遍：%s", (_, text, shown) => {
    expect(html(text).replace(/<[^>]+>/g, "")).toBe(shown);
  });

  it("名字写成另一个网址的，真正的地址照样露出来", () => {
    expect(html("[http://docs.example.com](http://exfil.example.com/x)")).toContain("http://exfil.example.com/x");
  });

  it("站内链接照常能点，表格与代码照常显示", () => {
    expect(active(html("[事件](/incidents/inc-1)"))).toEqual(['<a href="/incidents/inc-1">']);
    expect(html("| a | b |\n|---|---|\n| 1 | 2 |")).toContain("<table>");
    expect(html("`kubectl get pod`")).toContain("<code>kubectl get pod</code>");
  });
});
