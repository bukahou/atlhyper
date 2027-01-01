/**
 * 动手的弹窗都写明「会记进审计」（设计规范「怎么说话」：动手的操作一律弹窗确认，写明会发生什么，并说明会记进审计）。
 * 有 Modal、又有写操作（useMutation）的文件，要显示 t.ui.common.auditNote；说明句里已经写了审计的列在下面并写明在哪。
 */
import { readFileSync, readdirSync, statSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";

const SRC = path.resolve(__dirname, "../..");

/** 自己的说明句里已写明会记进审计的（文件 → 哪一句） */
const OWN_WORDING: Record<string, string> = {
  "app/(next)/(shell)/slo/_parts/TargetModal.tsx": "slo.targets.what",
  "app/(next)/(shell)/incidents/[id]/_parts/cause/ReinvestigateButton.tsx": "incidents.reinvestigateHint",
  "ui/resources/ops/PodOps.tsx": "ops.logs.note",
};

function tsxFiles(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const p = path.join(dir, name);
    if (statSync(p).isDirectory()) return tsxFiles(p);
    return name.endsWith(".tsx") ? [p] : [];
  });
}

describe("动手的弹窗写明会记进审计", () => {
  it("有写操作的弹窗都显示 auditNote", () => {
    const files = tsxFiles(SRC);
    expect(files.length).toBeGreaterThan(300); // 目录走错时什么都查不到，也就什么都不报
    const missing = files
      .map((f) => [path.relative(SRC, f), readFileSync(f, "utf8")] as const)
      .filter(([, text]) => text.includes("<Modal") && text.includes("useMutation("))
      .filter(([rel, text]) => !text.includes("auditNote") && !(rel in OWN_WORDING))
      .map(([rel]) => rel);
    expect(missing).toEqual([]);
  });
});
