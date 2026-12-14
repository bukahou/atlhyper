import { describe, expect, it } from "vitest";
import type { ServiceCall } from "@/api/observe-services";
import { servicesJa } from "@/i18n/locales/ui-services-ja";
import { servicesZh } from "@/i18n/locales/ui-services-zh";
import { callFacts, unresolvedText } from "./call-facts";

const k = servicesZh.detail.calls;
const units = servicesZh.units;

function call(over: Partial<ServiceCall>): ServiceCall {
  return {
    name: "checkout", namespace: "shop", type: "service", rps: 1, avgMs: 10, errorPct: 0, p95Ms: 20, timeSharePct: 10,
    basis: "caller", calleeCalls: null, calleeErrorPct: null, calleeP95Ms: null, mismatch: "", ...over,
  };
}

describe("callFacts", () => {
  it("调用方的数为主，被调方的另一小格，对不上时按码一句", () => {
    const f = callFacts(call({ errorPct: 30, p95Ms: 10004, calleeCalls: 98, calleeErrorPct: 0, calleeP95Ms: 27.1, mismatch: "response_lost" }), k, units);
    expect(f.figures).toBe("错误 30% · P95 10 秒");
    expect(f.callee).toBe("被调方记的：错误 0% · P95 27 毫秒");
    expect(f.note).toBe(k.mismatch.response_lost);
  });
  it("被调方有链路数据但一次都没记到", () => {
    const f = callFacts(call({ errorPct: 100, calleeCalls: 0, mismatch: "not_reached" }), k, units);
    expect(f.callee).toBe(k.calleeNone);
    expect(f.note).toBe(k.mismatch.not_reached);
  });
  it("对照：两边一致不出说明；被调方没有链路数据时写没法对照", () => {
    expect(callFacts(call({ calleeCalls: 50, calleeErrorPct: 0, calleeP95Ms: 18 }), k, units).note).toBeNull();
    expect(callFacts(call({}), k, units).callee).toBe(k.calleeUntraced);
  });
  it("旧版 Agent：按被调方记录算，写明，没有另一格", () => {
    const f = callFacts(call({ basis: "callee", errorPct: 0 }), k, units);
    expect(f.figures).toBe("错误 0% · P95 20 毫秒");
    expect(f.callee).toBeNull();
    expect(f.note).toBe(k.basisCallee);
  });
  it("数据库：本来就按调用一侧，没有另一格也不写没法对照", () => {
    const f = callFacts(call({ type: "database", namespace: "" }), k, units);
    expect(f.callee).toBeNull();
    expect(f.note).toBeNull();
  });
});

describe("unresolvedText", () => {
  it("有认不出的对端才写", () => {
    expect(unresolvedText({ peers: 2, calls: 40, errorPct: 7.5 }, k)).toBe("另有 2 个认不出是哪个服务的对端（40 次调用，错误 7.5%），不在上面。");
    expect(unresolvedText({ peers: 0, calls: 0, errorPct: 0 }, k)).toBeNull();
  });
});

describe("中日文键齐全", () => {
  it("说法码两种语言都有", () => {
    for (const code of ["not_reached", "response_lost"] as const) {
      expect(servicesZh.detail.calls.mismatch[code]).toBeTruthy();
      expect(servicesJa.detail.calls.mismatch[code]).toBeTruthy();
    }
    expect(Object.keys(servicesJa.detail.calls).sort()).toEqual(Object.keys(servicesZh.detail.calls).sort());
  });
});
