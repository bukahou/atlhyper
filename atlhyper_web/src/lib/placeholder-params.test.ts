import { readdirSync, statSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import { placeholderParams } from "./placeholder-params";

const APP = path.resolve(__dirname, "../app");

/** app/ 下所有的 page.tsx（相对路径） */
function pagesUnder(dir = ""): string[] {
  return readdirSync(path.join(APP, dir)).flatMap((name) => {
    const file = path.join(dir, name);
    if (statSync(path.join(APP, file)).isDirectory()) return pagesUnder(file);
    return name === "page.tsx" ? [file] : [];
  });
}

const paramsOf = (page: string) => [...page.matchAll(/\[([^\]]+)\]/g)].map((m) => m[1]);

describe("带参数的页面导出时的占位", () => {
  it("一个参数一个占位，主控按「两条下划线夹着参数名」认它", () => {
    expect(placeholderParams("ns", "name")).toEqual([{ ns: "__ns__", name: "__name__" }]);
  });

  const withParams = pagesUnder().filter((page) => paramsOf(page).length > 0);

  it("找得到带参数的页面", () => {
    expect(withParams.length).toBeGreaterThanOrEqual(8);
  });

  it.each(withParams)("%s 的每个参数都给了占位", async (page) => {
    const { generateStaticParams } = (await import(path.join(APP, page))) as { generateStaticParams?: () => unknown };
    expect(generateStaticParams?.()).toEqual(placeholderParams(...paramsOf(page)));
  });
});
