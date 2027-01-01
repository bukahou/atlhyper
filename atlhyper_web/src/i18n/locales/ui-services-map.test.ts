import { describe, expect, it } from "vitest";
import { spanText } from "@/lib/format/time";
import { fill } from "@/lib/format/template";
import { ja } from "./ja";
import { zh } from "./zh";

// 入口状态按多长一段算由后端给（entryWindowSeconds）：文案里不写死数字
describe("依赖图入口状态的说明", () => {
  it.each([["zh", zh, "最近 5 分钟"], ["ja", ja, "直近 5 分"]] as const)("%s：时间长度套后端给的值", (_, t, want) => {
    const note = t.ui.services.graph.side.entryNote;
    expect(note).toContain("{span}");
    expect(note).not.toMatch(/\d+ ?分/);
    expect(fill(note, { span: spanText(300, t.ui.time.span) })).toContain(want);
  });
});
