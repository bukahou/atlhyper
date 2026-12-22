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
});
