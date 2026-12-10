import { describe, it, expect } from "vitest";
import type { RoleBudget } from "@/api/ai-provider";
import { uiZh } from "@/i18n/locales/ui-zh";
import { uiJa } from "@/i18n/locales/ui-ja";
import { autoInvestigationText, roleWhen } from "./role-text";

const budget = (role: string, severity: string, mode = "always") =>
  ({ role, autoTriggerMinSeverity: severity, autoTriggerMode: mode }) as unknown as RoleBudget;

// 设置 → AI 里自动调查的说明是一个口径：用途一行只写什么时候运行，复发时的限制只在档位卡下那一句（数由后端给）
describe("自动调查的说明", () => {
  it("用途一行不再写「复发后再升级也再运行」，复发时的限制指向档位卡（中日文）", () => {
    for (const ui of [uiZh, uiJa]) {
      for (const b of [budget("background", "low"), budget("analysis", "high")]) {
        const text = roleWhen(b, ui.ai);
        expect(text).not.toMatch(/含复发后再升级|再発後の昇格を含む/);
        expect(text).toContain(ui.ai.autonomy.title);
      }
    }
  });

  it("档位卡下的一句：什么时候查、复发时什么时候不查、例外不受间隔与次数限制、手动不受限；数从 limits 来", () => {
    const zh = autoInvestigationText({ reinvestigateAfterSeconds: 21600, autoInvestigationsPerDay: 3 }, uiZh.ai.autonomy, uiZh.notify.duration);
    for (const want of ["开立时", "升级到「事件中」", "复发", "6 小时", "3 次", "严重度升高或成员变多", "不受间隔与次数限制", "手动重新调查不受限"]) {
      expect(zh).toContain(want);
    }
    const other = autoInvestigationText({ reinvestigateAfterSeconds: 7200, autoInvestigationsPerDay: 5 }, uiZh.ai.autonomy, uiZh.notify.duration);
    expect(other).toContain("2 小时");
    expect(other).toContain("5 次");
    const ja = autoInvestigationText({ reinvestigateAfterSeconds: 21600, autoInvestigationsPerDay: 3 }, uiJa.ai.autonomy, uiJa.notify.duration);
    for (const want of ["6 時間", "3 回", "手動"]) {
      expect(ja).toContain(want);
    }
  });
});
