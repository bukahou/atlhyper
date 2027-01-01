import { describe, expect, it, vi } from "vitest";
import { AxiosError, CanceledError, type AxiosResponse } from "axios";
import { answeredByServer, createConnectionMonitor, isUnreachable, type ConnectionState } from "./connection";
import { SessionUnavailableError } from "@/lib/login/session-token";

const withResponse = (status: number, data: unknown) =>
  new AxiosError("x", "ERR_BAD_RESPONSE", undefined, undefined, { status, data } as AxiosResponse);

describe("连不上，和「服务端说不行」是两回事", () => {
  it("没有收到回应（网络错误、超时）是连不上", () => {
    expect(isUnreachable(new AxiosError("Network Error", "ERR_NETWORK"))).toBe(true);
    expect(isUnreachable(new AxiosError("timeout", "ECONNABORTED"))).toBe(true);
  });

  it("主控停着时网关替它回的 502 / 503 / 504 是连不上；不是主控那种 JSON 的 500 也算", () => {
    for (const status of [502, 503, 504]) expect(isUnreachable(withResponse(status, "<html>upstream error</html>"))).toBe(true);
    expect(isUnreachable(withResponse(500, "Internal Server Error"))).toBe(true);
    expect(isUnreachable(withResponse(503, ""))).toBe(true);
  });

  it("服务端自己回的出错（带 error 或 code 的 JSON）不是连不上，哪怕也是 5xx", () => {
    expect(isUnreachable(withResponse(504, { error: "x", code: "upstream_timeout" }))).toBe(false);
    expect(isUnreachable(withResponse(500, { error: "x" }))).toBe(false);
  });

  it("没登录、没权限、不存在不是连不上", () => {
    for (const status of [401, 403, 404, 429]) expect(isUnreachable(withResponse(status, { error: "x" }))).toBe(false);
  });

  it("主动取消的请求不是连不上", () => {
    expect(isUnreachable(new CanceledError("x"))).toBe(false);
  });

  it("换令牌时连不上也算；换令牌时服务端出错不算", () => {
    expect(isUnreachable(new SessionUnavailableError(true))).toBe(true);
    expect(isUnreachable(new SessionUnavailableError(false))).toBe(false);
  });

  it("4xx 一律算服务端回的（探测只看有没有人答）", () => {
    expect(answeredByServer(401, null)).toBe(true);
    expect(answeredByServer(200, "x")).toBe(true);
    expect(answeredByServer(500, "Internal Server Error")).toBe(false);
  });
});

function harness(answers: boolean[]) {
  let clock = 1000;
  const timers: (() => void)[] = [];
  const states: ConnectionState[] = [];
  const probe = vi.fn(async () => answers.shift() ?? false);
  const monitor = createConnectionMonitor({
    probe,
    now: () => clock,
    schedule: (run) => void timers.push(run),
    onChange: (s) => states.push(s),
  });
  const settle = async () => {
    for (let i = 0; i < 5; i++) await Promise.resolve();
  };
  return { monitor, probe, timers, states, settle, tick: (ms: number) => (clock += ms) };
}

describe("连接状态", () => {
  it("一次请求没回来先探一次：探得到就不说连不上（单个慢查询超时不算断）", async () => {
    const h = harness([true]);
    h.monitor.reportOk();
    h.monitor.reportLost();
    await h.settle();
    expect(h.probe).toHaveBeenCalledTimes(1);
    expect(h.states).toEqual([]);
    expect(h.timers).toHaveLength(0);
  });

  it("探不到：说连不上，并带上最后一次取到数据的时刻；隔一会儿再探，探到了自己恢复", async () => {
    const h = harness([false, false, true]);
    h.monitor.reportOk();
    h.tick(5000);
    h.monitor.reportLost();
    await h.settle();
    expect(h.states).toEqual([{ down: true, lastOkAt: 1000 }]);
    h.timers.shift()!();
    await h.settle();
    expect(h.states).toHaveLength(1); // 还是连不上：不重复通知
    h.timers.shift()!();
    await h.settle();
    expect(h.states.at(-1)).toEqual({ down: false, lastOkAt: 6000 });
    expect(h.timers).toHaveLength(0);
  });

  it("第一次打开就连不上：没有最后一次的时刻", async () => {
    const h = harness([false]);
    h.monitor.reportLost();
    await h.settle();
    expect(h.states).toEqual([{ down: true, lastOkAt: null }]);
  });

  it("断着的时候别的请求先回来了：立刻恢复，之后那次探测的结果不再翻回去", async () => {
    const h = harness([false, false]);
    h.monitor.reportLost();
    await h.settle();
    h.monitor.reportOk();
    expect(h.states.at(-1)?.down).toBe(false);
    h.timers.shift()!();
    await h.settle();
    expect(h.states.at(-1)?.down).toBe(false);
    expect(h.probe).toHaveBeenCalledTimes(1);
  });

  it("同时失败的几个请求只探一次", async () => {
    const h = harness([false]);
    h.monitor.reportLost();
    h.monitor.reportLost();
    await h.settle();
    h.monitor.reportLost();
    await h.settle();
    expect(h.probe).toHaveBeenCalledTimes(1);
    expect(h.states).toHaveLength(1);
  });
});
