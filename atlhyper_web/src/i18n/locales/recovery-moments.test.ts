import { describe, expect, it } from "vitest";
import { incidentsZh } from "./ui-incidents-zh";
import { incidentsJa } from "./ui-incidents-ja";
import { insightZh } from "./ui-insight-zh";
import { insightJa } from "./ui-insight-ja";
import { zhIncidentDetail } from "./incident-zh";
import { jaIncidentDetail } from "./incident-ja";

// 「恢复」有三个时刻，各一个固定叫法：服务恢复（Pod 就绪等，按当前快照）/ 风险回落（事件时长、平均恢复时间、复盘的「恢复」都算到这一刻）/
// 进入恢复观察（风险回落后再保持一段时间）。同一个数旁边的说明要写它真正算到的那一刻
const terms = {
  zh: { fall: "风险回落", observe: "进入恢复观察", service: "服务恢复" },
  ja: { fall: "リスク低下", observe: "回復観察に入", service: "サービス回復" },
};

describe("恢复的三个时刻", () => {
  it("平均恢复时间：结论那句与旁边卡上的口径说的是同一刻（风险回落）", () => {
    expect(insightZh.codes["incidents.mttr"]).toContain(terms.zh.fall);
    expect(incidentsZh.stats.mttrBasis).toContain(terms.zh.fall);
    expect(incidentsZh.stats.mttrBasis).not.toContain(terms.zh.observe);
    expect(insightJa.codes["incidents.mttr"]).toContain(terms.ja.fall);
    expect(incidentsJa.stats.mttrBasis).toContain(terms.ja.fall);
    expect(incidentsJa.stats.mttrBasis).not.toContain(terms.ja.observe);
  });
  it("复盘的「恢复」：开立 → 风险回落", () => {
    expect(incidentsZh.postmortem.timesHint.recover).toBe(`开立 → ${terms.zh.fall}`);
    expect(incidentsJa.postmortem.timesHint.recover).toBe(`起票 → ${terms.ja.fall}`);
  });
  it("建议的时效：用的是进入恢复观察的时刻，就写进入恢复观察", () => {
    expect(incidentsZh.investigation.advice.recovered).toContain(`{since} 已${terms.zh.observe}`);
    expect(incidentsJa.investigation.advice.recovered).toContain(terms.ja.observe);
  });
  it("页头按当前快照的那一刻叫服务恢复", () => {
    expect(zhIncidentDetail.actualRecovery).toBe(`${terms.zh.service}：{time}`);
    expect(jaIncidentDetail.actualRecovery).toBe(`${terms.ja.service}：{time}`);
  });
});
