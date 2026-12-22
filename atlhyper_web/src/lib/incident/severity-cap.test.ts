import { describe, expect, it } from "vitest";
import { zhIncidentDetail } from "@/i18n/locales/incident-zh";
import { jaIncidentDetail } from "@/i18n/locales/incident-ja";
import { severityCapText } from "./severity-cap";

const sevZh = { low: "低", medium: "中", high: "高", critical: "严重" };
const sevJa = { low: "低", medium: "中", high: "高", critical: "重大" };
const stuck = { reason: "old_version_serving" as const, riskSeverity: "critical" as const, ceiling: "high" as const, available: 2, desired: 2 };

describe("severityCapText", () => {
  it("按原因码取说法、填档位与副本数（中日文）", () => {
    expect(severityCapText(stuck, zhIncidentDetail.timelineSeverityCapped, sevZh, "x")).toBe(
      "风险已到「严重」，严重度停在「高」：新版本起不来，旧版本还在服务（可用 2 / 2）",
    );
    expect(severityCapText({ ...stuck, reason: "replicas_available", available: 3, desired: 3 }, zhIncidentDetail.timelineSeverityCapped, sevZh, "x")).toBe(
      "风险已到「严重」，严重度停在「高」：可用副本够数（可用 3 / 3）",
    );
    expect(severityCapText(stuck, jaIncidentDetail.timelineSeverityCapped, sevJa, "x")).toBe(
      "リスクは「重大」相当だが、重大度は「高」で据え置き：新しいバージョンが起動できず、旧バージョンがサービスを継続中（利用可能 2 / 2）",
    );
  });
  it("不认得的原因码用种类的说法", () => {
    expect(severityCapText({ ...stuck, reason: "other" as never }, zhIncidentDetail.timelineSeverityCapped, sevZh, "严重度封顶")).toBe("严重度封顶");
  });
});
