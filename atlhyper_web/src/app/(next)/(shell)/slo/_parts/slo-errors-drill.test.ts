import { describe, expect, it } from "vitest";
import type { SLODomainErrors, SLOErrorBucket } from "@/api/slo";
import { beforeKept, drillOf } from "./SloErrorsDrill";

const bucket = (errors5xx: number, errors4xx: number) =>
  ({ from: "2026-12-06T11:00:00Z", to: "2026-12-06T12:00:00Z", errors5xx, errors4xx, requests: 100, sharePct: 0 }) as SLOErrorBucket;
const backends = [
  { namespace: "ns", service: "web", errors5xx: 3, hasTraces: true, traceService: "web" },
  { namespace: "ns", service: "api", errors5xx: 0, hasTraces: true, traceService: "api" },
] as unknown as SLODomainErrors["backends"];

describe("drillOf", () => {
  it("这一格有 5xx：看服务端的，只列 5xx 出在的后端", () => {
    const d = drillOf(bucket(2, 5), backends);
    expect(d?.errorClass).toBe("server");
    expect(d?.shown.map((b) => b.service)).toEqual(["web"]);
  });

  it("只有 4xx：看调用方的，列全部后端", () => {
    const d = drillOf(bucket(0, 27), backends);
    expect(d?.errorClass).toBe("client");
    expect(d?.shown.map((b) => b.service)).toEqual(["web", "api"]);
  });

  it("5xx、4xx 都没有：不往下看", () => {
    expect(drillOf(bucket(0, 0), backends)).toBeNull();
  });
});

describe("beforeKept：那一天的链路与错误还留不留着", () => {
  it("整格早于最早留到的那一刻才算没有了；压着边的还给链接；不知道最早留到几时的照给", () => {
    const b = bucket(2, 0);
    expect(["2026-12-06T12:00:00Z", "2026-12-06T11:30:00Z", null, undefined].map((at) => beforeKept(b, at))).toEqual([true, false, false, false]);
  });
});
