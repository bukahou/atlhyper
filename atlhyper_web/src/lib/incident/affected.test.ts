import { describe, expect, it } from "vitest";
import { zhIncidentGrouping } from "@/i18n/locales/incident-zh";
import { jaIncidentGrouping } from "@/i18n/locales/incident-ja";
import type { IncidentAffected } from "@/types/incident-grouping";
import { affectedRowText, affectedUncheckedText, showAffected } from "./affected";

const gateway: IncidentAffected = {
  entityKey: "shop/service/gateway", kind: "service", via: "shop/service/checkout", edge: "calls",
  firstSeen: "2026-01-01T00:00:10Z", lastSeen: "2026-01-01T00:00:27Z", failedCalls: 27, peakErrorPct: 4.4, source: "caller_edge",
};
const host: IncidentAffected = {
  entityKey: "_cluster/host/shop.example.com", kind: "external", via: "shop/ingress/gateway", edge: "serves",
  firstSeen: "2026-01-01T00:00:10Z", lastSeen: "2026-01-01T00:00:30Z", failedCalls: 3, peakErrorPct: null, source: "probe",
};

describe("affectedRowText", () => {
  it("码按中日文取说法，数照后端给的填", () => {
    expect(affectedRowText(gateway, zhIncidentGrouping)).toEqual({
      key: "shop/service/gateway", kind: "服务", name: "gateway", via: "经 checkout · 调用",
      failed: "调它失败 27 次", peak: "峰值错误率 4.4%", source: "调用方的记录",
    });
    expect(affectedRowText(gateway, jaIncidentGrouping).failed).toBe("呼び出し失敗 27 回");
  });
  it("域名：经入口、连续失败次数，没有错误率", () => {
    const row = affectedRowText(host, zhIncidentGrouping);
    expect(row).toMatchObject({ kind: "域名", name: "shop.example.com", via: "经 gateway · 经过", failed: "连续失败 3 次", peak: "", source: "外部探测" });
  });
});

describe("showAffected / affectedUncheckedText", () => {
  it("有记录或没取到调用数据才出这一栏；取到过而没有、记在源头的、没算过的（改版前）不出", () => {
    expect(showAffected({ impacts: [gateway], impactsStatus: "ok" })).toBe(true);
    expect(showAffected({ impacts: [], impactsStatus: "no_data" })).toBe(true);
    expect(showAffected({ impacts: [], impactsStatus: "ok" })).toBe(false);
    expect(showAffected({ impacts: [], impactsStatus: "under_root" })).toBe(false);
    expect(showAffected({ impacts: [], impactsStatus: "not_recorded" })).toBe(false);
  });
  it("没取到过的证据类别写成一句；都取到过为空串", () => {
    expect(affectedUncheckedText(["ingress_slo", "probe"], zhIncidentGrouping)).toBe("没取到：入口的请求统计 / 外部探测（这几类的对象可能没记上）");
    expect(affectedUncheckedText([], zhIncidentGrouping)).toBe("");
  });
});
