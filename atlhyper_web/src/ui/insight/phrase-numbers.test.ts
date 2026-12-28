import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { zh } from "@/i18n/locales/zh";
import type { InsightPhrase } from "@/api/insight";

vi.mock("@/i18n/context", () => ({ useI18n: () => ({ t: zh, language: "zh" }) }));
import { usePhraseText } from "./usePhraseText";

const Phrase = ({ phrase }: { phrase: InsightPhrase }) => usePhraseText()(phrase);
const text = (code: string, params: Record<string, string | number>) => renderToStaticMarkup(createElement(Phrase, { phrase: { code, params } as unknown as InsightPhrase }));

describe("结论里的数", () => {
  it("个数带千分位，与图上、列表上的写法一致", () => {
    expect(text("logs.errors", { span: 3600, total: 561157, count: 1234 })).toBe("这 1 小时共 561,157 条日志，其中 1,234 条是错误。");
    expect(text("logs.ok", { span: 3600, total: 999 })).toBe("这 1 小时共 999 条日志，没有错误。");
  });

  it("百分比取一位小数；有但很小的不写成 0", () => {
    const failed = (errorPct: number) => text("traces.errors", { service: "checkout", span: 7 * 86400, total: 72456, errorPct });
    expect(failed(1.37)).toContain("有 1.4% 出错");
    expect(failed(0.01)).toContain("有 0.01% 出错");
    expect(failed(0.0014)).toContain("有 0.0014% 出错");
    expect(failed(0.0002)).toContain("有 &lt;0.001% 出错");
    expect(text("infra.usage", { cpuPct: 0, memoryPct: 40.04 })).toBe("CPU 用了 0%，内存 40%。"); // 真的是 0 照写 0
  });
});
