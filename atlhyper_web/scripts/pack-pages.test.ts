import { mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { gunzipSync } from "node:zlib";
import { afterEach, describe, expect, it } from "vitest";
import { packPages } from "./pack-pages.mjs";

const dirs: string[] = [];
afterEach(() => dirs.splice(0).forEach((dir) => rmSync(dir, { recursive: true })));

/** 一份导出的页面与整理到的目录（里面留着上一次的文件） */
function exported(files: Record<string, string>): { from: string; to: string } {
  const root = mkdtempSync(path.join(tmpdir(), "pack-pages-"));
  dirs.push(root);
  const [from, to] = [path.join(root, "out"), path.join(root, "dist")];
  for (const [file, text] of [...Object.entries(files).map(([f, t]) => [path.join(from, f), t]), [path.join(to, "old.html.gz"), ""]]) {
    mkdirSync(path.dirname(file), { recursive: true });
    writeFileSync(file, text);
  }
  return { from, to };
}

const listed = (dir: string) => (readdirSync(dir, { recursive: true, withFileTypes: true }).filter((e) => e.isFile()).map((e) => path.relative(dir, path.join(e.parentPath, e.name))) as string[]).sort();

const PAGES = {
  "index.html": "<html>home</html>",
  "services/__ns__/__name__/__next._tree.txt": "tree",
  "_next/static/chunks/a.js": "a()",
  "_next/static/chunks/a.js.map": "{}",
  "_next/static/media/f.woff2": "font",
  "icon.png": "png",
  "_not-found.html": "<html>404</html>",
  "_not-found/__next._tree.txt": "tree",
  "kit.html": "<html>kit</html>",
  "kit.txt": "kit",
  "kit/__next._tree.txt": "tree",
};

describe("把导出的页面整理成主控要编进去的样子", () => {
  it("文字压好，图片与字体原样；上一次的、用不到的不留；设计规范页不带", () => {
    const { from, to } = exported(PAGES);
    packPages(from, to, { kit: false });
    expect(listed(to)).toEqual(["_next/static/chunks/a.js.gz", "_next/static/media/f.woff2", "icon.png", "index.html.gz", "services/__ns__/__name__/__next._tree.txt.gz"]);
    expect(gunzipSync(readFileSync(path.join(to, "index.html.gz"))).toString()).toBe(PAGES["index.html"]);
    expect(readFileSync(path.join(to, "icon.png"), "utf8")).toBe("png");
  });

  it("浏览器测试用的那一份带设计规范页", () => {
    const { from, to } = exported(PAGES);
    packPages(from, to, { kit: true });
    expect(listed(to).filter((f) => f.startsWith("kit"))).toEqual(["kit.html.gz", "kit.txt.gz", "kit/__next._tree.txt.gz"]);
  });

  it("没有导出页面时报错，不留下一个空目录", () => {
    const { from, to } = exported({ "icon.png": "png" });
    expect(() => packPages(from, to, { kit: false })).toThrow("index.html");
    expect(listed(to)).toEqual(["old.html.gz"]);
  });
});
