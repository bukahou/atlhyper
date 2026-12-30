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
    expect(text("services.ok", { total: 561157 })).toBe("561,157 个服务都正常。");
    expect(text("services.ok", { total: 999 })).toBe("999 个服务都正常。");
  });

  it("百分比取一位小数；有但很小的不写成 0", () => {
    const failed = (errorPct: number) => text("service.failing", { span: 7 * 86400, errorPct, p95Ms: 80 });
    expect(failed(1.37)).toContain("错误率 1.4%，");
    expect(failed(0.01)).toContain("错误率 0.01%，");
    expect(failed(0.0014)).toContain("错误率 0.0014%，");
    expect(failed(0.0002)).toContain("错误率 &lt;0.001%，");
    expect(text("infra.usage", { cpuPct: 0, memoryPct: 40.04 })).toBe("CPU 用了 0%，内存 40%。"); // 真的是 0 照写 0
  });
});
