/** Node 的版本写在镜像、流水线与 README 几处：要一样，否则测的与跑的不是同一个 */
import { readFileSync } from "node:fs";
import path from "node:path";
import { expect, it } from "vitest";

const ROOT = path.resolve(__dirname, "../..");
const read = (file: string) => readFileSync(path.join(ROOT, file), "utf8");
const image = /^ARG NODE_VERSION=(\d+)$/m.exec(read("deploy/docker/Dockerfile.controller"))?.[1];

it.each([
  [".github/workflows/test.yml", /node-version: (\d+)/g],
  ["README.md", /Node\.js (\d+)/g],
  ["docs/static/readme/README_zh.md", /Node\.js (\d+)/g],
  ["docs/static/readme/README_ja.md", /Node\.js (\d+)/g],
])("%s 写的 Node 版本与构建镜像时用的一样", (file, pattern) => {
  expect(image, "Dockerfile.controller 里找得到 NODE_VERSION").toBeDefined();
  const found = [...read(file).matchAll(pattern)].map((m) => m[1]);
  expect(found.length, `${file} 里写了版本`).toBeGreaterThan(0);
  expect(new Set(found)).toEqual(new Set([image]));
});
