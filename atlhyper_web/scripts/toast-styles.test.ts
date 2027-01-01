/** 主控只许页面用自己的样式，另放行提示条的库（sonner）自己加的那一段：升级这个库后指纹要跟着换，不然提示条没有样式 */
import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import path from "node:path";
import { expect, it } from "vitest";

const WEB = path.resolve(__dirname, "..");
const fingerprint = (css: string) => `'sha256-${createHash("sha256").update(css).digest("base64")}'`;

it("主控放行的样式指纹与装着的 sonner 一致", () => {
  const library = readFileSync(path.join(WEB, "node_modules/sonner/dist/index.mjs"), "utf8");
  const css = /__insertCSS\((".*?[^\\]")\);/.exec(library)?.[1];
  expect(css, "库里找得到它加的那段样式").toBeDefined();
  const policy = readFileSync(path.join(WEB, "../atlhyper_master/api/webui/headers.go"), "utf8");
  expect(policy).toContain(`const toastStyles = "${fingerprint("")} ${fingerprint(JSON.parse(css!))}"`);
});
