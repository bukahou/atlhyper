/**
 * 规则一览里的重发间隔是人自己按秒填的：照填的写，不四舍五入成别的数。
 */
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { describe, expect, it, vi } from "vitest";
import { zh } from "@/i18n/locales/zh";

vi.mock("@/i18n/context", () => ({ useI18n: () => ({ t: zh, language: "zh" }) }));
const { MOCK_NOTIFY_RULES } = await import("@/mock/notify");
const { RulesTab } = await import("./RulesTab");

const nothing = () => {};
const shown = (repeatIntervalSeconds: number | null) => {
  MOCK_NOTIFY_RULES.splice(1);
  MOCK_NOTIFY_RULES[0] = { ...MOCK_NOTIFY_RULES[0], repeatIntervalSeconds };
  const tab = createElement(RulesTab, { mode: "demo", onEdit: nothing, onDelete: nothing, onTest: nothing });
  return renderToStaticMarkup(createElement(QueryClientProvider, { client: new QueryClient() }, tab));
};
const repeat = (text: string) => `${zh.ui.notify.ruleRepeat}${zh.ui.join.colon}${text}<`;

describe("规则的重发间隔", () => {
  it.each([
    [330, "330 秒"],
    [5400, "90 分钟"],
    [129600, "36 小时"],
    [172800, "2 天"],
    [null, zh.notifications.rules.timingUseGlobal],
  ])("%s → %s", (seconds, want) => expect(shown(seconds)).toContain(repeat(want)));
});
