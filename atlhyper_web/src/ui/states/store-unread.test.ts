/**
 * 一块的数据来源断了、这一块又是空的：说数据停在几点，不知道的说连不上数据源；不写「没有」「都正常」，也不说成集群还没上报。
 * 新鲜度由后端判，这里换成固定的一份。
 */
import { createElement, type ReactElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { QueryClient, QueryClientProvider, type UseQueryResult } from "@tanstack/react-query";
import { AxiosError } from "axios";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { zh } from "@/i18n/locales/zh";

vi.mock("@/i18n/context", () => ({ useI18n: () => ({ t: zh, language: "zh" }) }));
const pick = (state: object) => (selector?: (s: never) => unknown) => (selector ? selector(state as never) : state);
vi.mock("@/store/connectionStore", () => ({ useConnectionStore: pick({ down: false, lastOkAt: null }) }));
vi.mock("@/hooks/useCurrentCluster", () => ({ useCurrentCluster: () => ({ clusterId: "east", hasCluster: true, listLoaded: true, listFailed: false }) }));

const { signalFreshnessQuery } = await import("@/queries/observe-freshness");
const { QueryBlock } = await import("./QueryBlock");
const { LoadFailed } = await import("./LoadFailed");
const { PendingStats } = await import("./PendingStats");

let signals: object[] = [];
const html = (el: ReactElement) => {
  const client = new QueryClient();
  client.setQueryData(signalFreshnessQuery("east").queryKey, { signals } as never);
  return renderToStaticMarkup(createElement(QueryClientProvider, { client }, el));
};
const ALL_FINE = "三个服务都正常";
const empty = () => {
  const query = { data: [], error: null, isPending: false, isError: false, isRefetchError: false, dataUpdatedAt: 0, refetch: () => {} } as unknown as UseQueryResult<string[]>;
  return html(createElement(QueryBlock<string[]>, { query, signal: "traces", isEmpty: (d: string[]) => d.length === 0, empty: ALL_FINE } as never, (() => null) as never));
};
const noSnapshot = new AxiosError("404", undefined, undefined, undefined, { status: 404, data: { error: "", code: "no_snapshot" } } as never);
const both = (status: string, lastDataAt?: string) => ["metrics", "traces"].map((signal) => ({ signal, status, lagSeconds: 0, lastDataAt }));

beforeEach(() => void (signals = []));

describe("数据来源断了", () => {
  it("空着的一块：不知道停在几点的写连不上数据源，知道的写几点；没断的照旧", () => {
    signals = both("stale");
    expect(empty()).toContain(zh.observeFailure.unavailable);
    expect(empty()).not.toContain(ALL_FINE);
    signals = both("stale", "2026-11-30T05:10:00Z");
    expect(empty()).toContain(zh.ui.states.stale.split("{time}")[0]);
    expect(empty()).not.toContain(ALL_FINE);
    signals = both("live", "2026-11-30T05:10:00Z");
    expect(empty()).toContain(ALL_FINE);
  });

  it("还没有数据的一块（no_snapshot）：存储查不了时不说成集群还没上报", () => {
    const failed = () => html(createElement(LoadFailed, { query: { error: noSnapshot, refetch: () => {} } }));
    const stats = () => html(createElement(PendingStats, { labels: ["CPU"], error: noSnapshot }));
    signals = both("stale");
    for (const out of [failed(), stats()]) {
      expect(out).toContain(zh.observeFailure.unavailable);
      expect(out).not.toContain(zh.ui.states.noSnapshotShort);
    }
    signals = both("absent");
    expect(failed()).toContain(zh.ui.states.noSnapshot);
    expect(stats()).toContain(zh.ui.states.noSnapshotShort);
  });
});
