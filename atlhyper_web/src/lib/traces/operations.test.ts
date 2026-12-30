import { describe, expect, it } from "vitest";
import type { TraceOperation } from "@/api/observe-apm";
import { operationKey, shownOperations, traceIdIn } from "./operations";

const op = (service: string, name: string, over: Partial<TraceOperation> = {}): TraceOperation => ({
  service, name, namespace: "shop", environment: "prod", requests: 10, errorPct: 0, p50Ms: 5, p95Ms: 9, totalMs: 50, sharePct: 10, barPct: 10, slow: false, usualMs: null, sampling: null, ...over,
});
const rows = [op("shop-gateway", "GET /cart"), op("shop-gateway", "POST /orders", { errorPct: 0.0014 }), op("checkout", "POST /orders", { slow: true }), op("checkout", "run", { namespace: "jobs" })];
const all = { text: "", only: "", service: "", namespace: "" } as const;
const names = (f: Partial<Parameters<typeof shownOperations>[1]>) => shownOperations(rows, { ...all, ...f }).map((o) => `${o.service} ${o.name}`);

describe("接口清单的即时筛选", () => {
  it("接口名与服务名都搜，不分大小写，几个词都要有；先后不变", () => {
    expect(names({})).toHaveLength(4);
    expect(names({ text: "ORDERS" })).toEqual(["shop-gateway POST /orders", "checkout POST /orders"]);
    expect(names({ text: " gateway  post " })).toEqual(["shop-gateway POST /orders"]);
    expect(names({ text: "nothing" })).toEqual([]);
  });
  it("失败得再少也算有失败；慢不慢看后端判的", () => {
    expect(names({ only: "failed" })).toEqual(["shop-gateway POST /orders"]);
    expect(names({ only: "slow" })).toEqual(["checkout POST /orders"]);
  });
  it("同名的服务在两个命名空间里分得开；没写命名空间时都要", () => {
    expect(names({ service: "checkout", namespace: "jobs" })).toEqual(["checkout run"]);
    expect(names({ service: "checkout" })).toHaveLength(2);
  });
});

it("一行的标识带着环境", () => {
  expect(operationKey(op("a", "x"))).not.toBe(operationKey(op("a", "x", { environment: "dev" })));
});

it("链路编号是 32 位十六进制", () => {
  expect(traceIdIn(" 4BF92F3577B34DA6A3CE929D0E0E4736 ")).toBe("4bf92f3577b34da6a3ce929d0e0e4736");
  expect(traceIdIn("4bf92f35")).toBe("");
  expect(traceIdIn("GET /orders")).toBe("");
});
