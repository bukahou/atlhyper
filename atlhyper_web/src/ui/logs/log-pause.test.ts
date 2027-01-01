import { describe, expect, it, vi } from "vitest";
import { InfiniteQueryObserver, QueryClient } from "@tanstack/react-query";
import { logPagesQuery } from "@/queries/observe-logs";
import type { LogQueryResult } from "@/types/model/log";
import { activePin, keptPin, listSpan, logListView, moreAfterPinStep, pauseStep, pinScope, type LogPin } from "./log-pause";

// 新条件的结果一直没回来（请求挂着）
vi.mock("@/queries/logs-fetch", () => ({ queryLogs: vi.fn(() => new Promise(() => {})) }));

const win = { from: "2026-12-01T00:00:00Z", to: "2026-12-01T01:00:00Z" };
const page = (body: string, window: LogQueryResult["window"] = win): LogQueryResult => ({
  logs: [{ body } as LogQueryResult["logs"][number]],
  total: 1,
  facets: {} as LogQueryResult["facets"],
  window,
  nextOffset: null,
  maxRows: 10000,
});
const filterOld = { since: "1h", search: "old" };
const filterNew = { since: "1h", search: "new" };

describe("暂停固定的时间窗与查询条件（含集群）绑在一起", () => {
  it("同一组条件下停的才生效；换了条件或换了集群就回到实时", () => {
    const pin: LogPin = { scope: pinScope("cluster-a", filterOld), window: win };
    expect(activePin(pin, pinScope("cluster-a", filterOld))).toBe(pin);
    expect(activePin(pin, pinScope("cluster-a", filterNew))).toBeNull();
    expect(activePin(pin, pinScope("cluster-b", filterOld))).toBeNull();
  });
});

describe("暂停与「加载更早的」只在停下时的那组条件里", () => {
  const a = pinScope("cluster-a", filterOld);
  const b = pinScope("cluster-a", filterNew);
  it("A 下停了、切到 B 再回到 A：是实时，不恢复 A 下那次暂停（顶栏换时间范围、换集群不经过筛选的清除）", () => {
    let pinned: LogPin | null = { scope: a, window: win };
    for (const scope of [b, a]) pinned = keptPin(pinned, scope);
    expect(pinned).toBeNull();
    expect(activePin(pinned, a)).toBeNull();
  });
  it("对照：一直在 A：暂停留着", () => {
    const pin: LogPin = { scope: a, window: win };
    expect(keptPin(pin, a)).toBe(pin);
  });
  const ready = { hasNextPage: true, isFetching: false, isPlaceholderData: false };
  it("在 A 下点了「加载更早的」、还没换到固定时间窗就切到 B：丢掉，不在 B 的固定时间窗上翻页", () => {
    expect(moreAfterPinStep(a, b, true, ready)).toBe("drop");
  });
  it("对照：同一组条件、换到了固定时间窗：翻一页；还没换到或正在取：等", () => {
    expect(moreAfterPinStep(a, a, true, ready)).toBe("fetch");
    expect(moreAfterPinStep(a, a, false, ready)).toBe("wait");
    expect(moreAfterPinStep(a, a, true, { ...ready, isFetching: true })).toBe("wait");
  });
  it("没有更早的页、或显示的是占位结果：丢掉这次请求，不留到以后", () => {
    expect(moreAfterPinStep(a, a, true, { ...ready, hasNextPage: false })).toBe("drop");
    expect(moreAfterPinStep(a, a, true, { ...ready, isPlaceholderData: true })).toBe("drop");
    expect(moreAfterPinStep(null, a, true, ready)).toBe("drop");
  });
});

describe("点暂停时显示的结果是不是这组条件的", () => {
  it("对照：结果是这组条件的：按这一页的时间窗固定（与原来一样）", () => {
    const current = page("x");
    expect(pauseStep(null, { data: { pages: [current] }, isPlaceholderData: false })).toEqual({ kind: "pin", window: win, page: current });
  });

  it("对照：已经停了：什么都不做；这一页没有时间窗（按链路查）：停不了", () => {
    const pin: LogPin = { scope: "s", window: win };
    expect(pauseStep(pin, { data: { pages: [page("x")] }, isPlaceholderData: false })).toEqual({ kind: "already" });
    expect(pauseStep(null, { data: { pages: [page("x", null)] }, isPlaceholderData: false })).toEqual({ kind: "none" });
    expect(pauseStep(null, { data: undefined, isPlaceholderData: false })).toEqual({ kind: "none" });
  });

  it("显示的是上一组条件留着的占位结果：不拿它固定，等这组条件的结果回来", () => {
    expect(pauseStep(null, { data: { pages: [page("old")] }, isPlaceholderData: true })).toEqual({ kind: "wait" });
  });

  it("停在这组条件的第一份结果上（还在等）：再点暂停什么都不做；结果回来后再点，按它的时间窗固定", () => {
    const waiting: LogPin = { scope: "s", window: null };
    expect(pauseStep(waiting, { data: { pages: [page("old")] }, isPlaceholderData: true })).toEqual({ kind: "already" });
    const fresh = { from: "2026-12-01T02:00:00Z", to: "2026-12-01T03:00:00Z" };
    const arrived = page("new", fresh);
    expect(pauseStep(waiting, { data: { pages: [arrived] }, isPlaceholderData: false })).toEqual({ kind: "pin", window: fresh, page: arrived });
  });
});

describe("列表怎么显示", () => {
  const fresh = { from: "2026-12-01T02:00:00Z", to: "2026-12-01T03:00:00Z" };
  const waiting: LogPin = { scope: "s", window: null };

  it("对照：实时时照常；固定了时间窗时写明停在哪", () => {
    expect(logListView(null, { data: { pages: [page("x")] }, isPlaceholderData: true })).toEqual({ waiting: false, pausedAt: null });
    expect(logListView({ scope: "s", window: win }, { data: { pages: [page("x")] }, isPlaceholderData: false })).toEqual({ waiting: false, pausedAt: win.to });
  });

  it("停了、这组条件的结果还没回来：不显示上一组条件的占位结果，显示加载中", () => {
    expect(logListView(waiting, { data: { pages: [page("old")] }, isPlaceholderData: true })).toEqual({ waiting: true, pausedAt: null });
    expect(logListView(waiting, { data: undefined, isPlaceholderData: false })).toEqual({ waiting: true, pausedAt: null });
  });

  it("停了、这组条件的结果回来了：显示它，写明停在它的终点", () => {
    expect(logListView(waiting, { data: { pages: [page("new", fresh)] }, isPlaceholderData: false })).toEqual({ waiting: false, pausedAt: fresh.to });
  });

  it("停了、这组条件的查询出错：照常显示错误，不一直转圈", () => {
    expect(logListView(waiting, { data: undefined, isPlaceholderData: false, isError: true })).toEqual({ waiting: false, pausedAt: null });
  });
});

describe("用真实的查询工厂：换了条件、新结果还没回来时点暂停", () => {
  it.each([
    ["改关键词", "cluster-a", filterNew],
    ["换集群", "cluster-b", filterOld],
  ])("%s：列表不显示上一份条件的结果（先加载中），暂停没有可固定的", (_, cluster, filter) => {
    const client = new QueryClient();
    const before = logPagesQuery("cluster-a", { ...filterOld, limit: 50 }, true, true);
    client.setQueryData(before.queryKey, { pages: [page("from-old-conditions")], pageParams: [0] });
    const observer = new InfiniteQueryObserver(client, before);
    const unsubscribe = observer.subscribe(() => {});
    observer.setOptions(logPagesQuery(cluster, { ...filter, limit: 50 }, true, true));
    const now = observer.getCurrentResult();
    expect(now.isPlaceholderData).toBe(false);
    expect(now.data).toBeUndefined();

    expect(pauseStep(activePin(null, pinScope(cluster, filter)), now)).toEqual({ kind: "none" });
    unsubscribe();
    client.clear();
  });

  it("对照：条件没变、结果是这组条件的：照旧按它的时间窗固定", () => {
    const client = new QueryClient();
    const opts = logPagesQuery("cluster-a", { ...filterOld, limit: 50 }, true, true);
    client.setQueryData(opts.queryKey, { pages: [page("current")], pageParams: [0] });
    const observer = new InfiniteQueryObserver(client, opts);
    const unsubscribe = observer.subscribe(() => {});
    const now = observer.getCurrentResult();
    expect(now.isPlaceholderData).toBe(false);
    expect(pauseStep(null, now)).toMatchObject({ kind: "pin", window: win, page: { logs: [{ body: "current" }] } });
    unsubscribe();
    client.clear();
  });
});

describe("地址里带了一段时间：列表就看这一段，不实时、也不用暂停", () => {
  const range = { from: "2026-11-30T02:00:00Z", to: "2026-11-30T03:00:00Z" };
  const current = { data: { pages: [page("x", range)] }, isPlaceholderData: false };
  it("取的就是这一段，不刷新", () => {
    expect(listSpan(range, null)).toEqual({ live: false, window: range });
  });
  it("展开一行、往前翻时不另外固定：不显示「已暂停」", () => {
    expect(pauseStep(null, current, range)).toEqual({ kind: "already" });
    expect(pauseStep(null, { data: undefined, isPlaceholderData: false }, range)).toEqual({ kind: "already" });
    expect(logListView(null, current)).toEqual({ waiting: false, pausedAt: null });
  });
  it("实时列表上停着时带着一段时间跳过来：那次暂停丢掉", () => {
    const pin: LogPin = { scope: pinScope("cluster-a", filterOld), window: win };
    const scope = pinScope("cluster-a", { startTime: range.from, endTime: range.to, search: "old" });
    expect(keptPin(pin, scope)).toBeNull();
    expect(listSpan(range, activePin(pin, scope))).toEqual({ live: false, window: range });
  });
  it("对照：没带时与原来一样：实时；停下后看固定的那一段；停在第一份结果上时不刷新、还没有固定的一段", () => {
    const scope = pinScope("cluster-a", filterOld);
    expect(listSpan(null, null)).toEqual({ live: true, window: null });
    expect(listSpan(null, { scope, window: win })).toEqual({ live: false, window: win });
    expect(listSpan(null, { scope, window: null })).toEqual({ live: false, window: null });
    expect(pauseStep(null, current, null)).toMatchObject({ kind: "pin", window: range });
  });
});
