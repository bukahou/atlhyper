/**
 * 一个类只在一份样式里定义：app.css 与 pages.css 都进全局，同一个类在两份里各写一套时后加载的会改掉前一份的样子，
 * 用到它的页面跟着多出或少掉留白。
 */
import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";

/** 顶层规则里单独定义的类（`.name{…}`，含逗号并列的；不含 `.a .b`、`.a.b`、@media 里的） */
export function definedClasses(css: string): Set<string> {
  const out = new Set<string>();
  let depth = 0;
  let selector = "";
  for (const ch of css.replace(/\/\*[\s\S]*?\*\//g, "")) {
    if (ch === "{") {
      if (depth === 0) for (const s of selector.split(",")) if (/^\.[a-z][\w-]*$/.test(s.trim())) out.add(s.trim());
      depth++;
      selector = "";
    } else if (ch === "}") {
      depth--;
      selector = "";
    } else selector += ch;
  }
  return out;
}

const load = (name: string) => definedClasses(readFileSync(path.join(__dirname, name), "utf8"));

describe("样式类不撞名", () => {
  it("认得出顶层单独定义的类", () => {
    expect([...definedClasses(".a{x:1} .b, .c{y:2} .d .e{z:3} .f.g{z:3} @media (max-width:1px){.h{x:1}} /* .i{} */")]).toEqual([".a", ".b", ".c"]);
  });

  it("app.css 与 pages.css 没有定义同一个类", () => {
    const pages = load("pages.css");
    expect(pages.size).toBeGreaterThan(50);
    expect([...load("app.css")].filter((c) => pages.has(c))).toEqual([]);
  });
});

describe("带序号的列表", () => {
  it("序号写在内容外面：写在里面时，标题一换行（块级）序号就单独占一行", () => {
    for (const name of ["app.css", "pages.css"]) expect(readFileSync(path.join(__dirname, name), "utf8")).not.toMatch(/list-style[^;}]*\binside\b/);
  });
});
