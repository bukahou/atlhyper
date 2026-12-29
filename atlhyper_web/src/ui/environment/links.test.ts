import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import type { Language } from "@/types/common";
import { anchorOf, environmentLink, HEADINGS, README } from "./links";

const ROOT = path.resolve(__dirname, "../../../..");

describe("「怎么开」的说明", () => {
  it("说明书里真有这些标题：改了标题这里就红", () => {
    for (const [language, file] of Object.entries(README) as [Language, string][]) {
      const headings = [...readFileSync(path.join(ROOT, file), "utf8").matchAll(/^#+ (.+)$/gm)].map((m) => m[1]);
      for (const [link, texts] of Object.entries(HEADINGS)) expect(headings, `${file} · ${link}`).toContain(texts[language]);
    }
  });

  it("锚点照 GitHub 的写法", () => {
    expect(anchorOf("Collect the logs of containers")).toBe("collect-the-logs-of-containers");
    expect(environmentLink("container_logs", "en")).toMatch(/README\.md#collect-the-logs-of-containers$/);
    expect(environmentLink("connect_apps", "zh")).toMatch(/README_zh\.md#%E6%8E%A5%E4%B8%8A%E5%BA%94%E7%94%A8$/);
  });
});
