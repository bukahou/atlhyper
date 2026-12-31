import { describe, expect, it } from "vitest";
import { getTranslations } from "@/i18n";
import { usageLine } from "./incident-usage";

type Usage = Parameters<typeof usageLine>[0];
const usage = (programs: object[]) => ({ host: "node-2", outside: false, resource: "cpu", span: "peak", state: "ok", total: 80, programs }) as unknown as Usage;
const pods = { kind: "pods", name: "", inside: "", value: 25 };
const backup = { kind: "service", name: "backup.py", inside: "cron", value: 50 };

describe("事件里那一句", () => {
  it("名字是中文、日文时两边不留空格，是西文时留", () => {
    for (const [locale, first, second] of [["zh", "主要是所有的 Pod（25%）", "主要是 backup.py（50%）、所有的 Pod（25%）"], ["ja", "主にすべての Pod（25%）", "主に backup.py（50%）、すべての Pod（25%）"], ["en", "mostly All Pods (25%)", "mostly backup.py (50%), All Pods (25%)"]] as const) {
      const t = getTranslations(locale).ui;
      expect(usageLine(usage([pods]), t.whoUses, t.what.listSep)).toContain(first);
      expect(usageLine(usage([backup, pods]), t.whoUses, t.what.listSep)).toContain(second);
    }
  });
});
