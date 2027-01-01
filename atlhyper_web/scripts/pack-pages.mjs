/**
 * 把 next build 导出的页面（out/）整理到主控编译时要读的目录（atlhyper_master/api/webui/dist/）：
 * 文字类的压成 .gz（浏览器收就直接发，主控不用每次现压），图片与字体原样。
 * 整理完用 go build -tags webui 编出带页面的主控。
 *
 * 设计规范页（/kit）给开发和验收用：只有浏览器测试用的那一份带（KIT_PAGE=on），正式的主控里没有这一页。
 */
import { copyFileSync, existsSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { constants, gzipSync } from "node:zlib";

const TEXT = /\.(html|txt|js|css|json|svg)$/;
/** 发不出去的：源码映射；Next 另存的一份 404 页（用的是 404.html） */
const UNUSED = /\.map$|^_not-found[./]/;
const KIT = /^kit[./]/;

/**
 * @param {string} from next build 的 out 目录
 * @param {string} to 整理到哪；里面原来的删掉
 * @param {{ kit: boolean }} options
 */
export function packPages(from, to, { kit }) {
  if (!existsSync(path.join(from, "index.html"))) throw new Error(`${from} 里没有 index.html：先跑 next build`);
  rmSync(to, { recursive: true, force: true });
  let files = 0;
  let bytes = 0;
  for (const entry of readdirSync(from, { recursive: true, withFileTypes: true })) {
    const source = path.join(entry.parentPath, entry.name);
    const file = path.relative(from, source).split(path.sep).join("/");
    if (!entry.isFile() || UNUSED.test(file) || (!kit && KIT.test(file))) continue;
    const target = path.join(to, file);
    mkdirSync(path.dirname(target), { recursive: true });
    files++;
    if (!TEXT.test(file)) {
      copyFileSync(source, target);
      bytes += readFileSync(source).length;
      continue;
    }
    const packed = gzipSync(readFileSync(source), { level: constants.Z_BEST_COMPRESSION });
    writeFileSync(`${target}.gz`, packed);
    bytes += packed.length;
  }
  return { files, bytes };
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const web = path.resolve(import.meta.dirname, "..");
  const to = path.resolve(web, "../atlhyper_master/api/webui/dist");
  const { files, bytes } = packPages(path.join(web, "out"), to, { kit: process.env.KIT_PAGE === "on" });
  console.log(`页面整理好了：${files} 个文件，${(bytes / 1024 / 1024).toFixed(1)} MiB → ${path.relative(process.cwd(), to)}`);
}
