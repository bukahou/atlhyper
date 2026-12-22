/**
 * 连不上、权限还不知道、没有集群、没权限：同一块在这四种情况下各说各的，不混。
 * 服务端渲染读不到 zustand 改过的状态（它给初始值），所以两个 store 用可改的替身。
 */
import { createElement, type ReactElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { QueryClient, QueryClientProvider, type UseQueryResult } from "@tanstack/react-query";
import { AxiosError } from "axios";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { zh } from "@/i18n/locales/zh";

const auth = { permissions: [] as string[], meLoaded: false, meFailures: 0, user: { id: 1 } as unknown };
const link = { down: false, lastOkAt: null as number | null };
const cluster = { currentClusterId: "", listLoaded: false, listFailed: false };
vi.mock("@/i18n/context", () => ({ useI18n: () => ({ t: zh, language: "zh" }) }));
const pick = (state: object) => (selector?: (s: never) => unknown) => (selector ? selector(state as never) : state);
vi.mock("@/store/authStore", () => ({ useAuthStore: pick(auth) }));
vi.mock("@/store/connectionStore", () => ({ useConnectionStore: pick(link) }));
vi.mock("@/store/clusterStore", () => ({ useClusterStore: pick(cluster) }));

const { Locked } = await import("./Locked");
const { QueryBlock } = await import("./QueryBlock");
const { ConnectionBanner } = await import("./Connection");

const html = (el: ReactElement) => renderToStaticMarkup(createElement(QueryClientProvider, { client: new QueryClient() }, el));
const query = (over: object) =>
  ({ data: undefined, error: null, isPending: true, isError: false, isRefetchError: false, dataUpdatedAt: 0, refetch: () => {}, ...over }) as unknown as UseQueryResult<string>;
const block = (q: UseQueryResult<string>) => html(createElement(QueryBlock<string>, { query: q, requireCluster: true } as never, ((d: string) => d) as never));
const s = zh.ui.states;

beforeEach(() => {
  Object.assign(auth, { permissions: [], meLoaded: false, meFailures: 0 });
  Object.assign(link, { down: false, lastOkAt: null });
  Object.assign(cluster, { currentClusterId: "", listLoaded: false, listFailed: false });
});

describe("锁", () => {
  it("权限没取到、又连不上：说连不上，不说要更高的权限", () => {
    Object.assign(auth, { meFailures: 1 });
    Object.assign(link, { down: true });
    const out = html(createElement(Locked, { need: "logs.read" }));
    expect(out).toContain(s.connection.title);
    expect(out).not.toContain(s.lockedSee);
    expect(out).not.toContain(s.lockedAskAdmin);
  });

  it("还在取：正在确认权限；取到了确实没有：才上锁", () => {
    expect(html(createElement(Locked, { need: "logs.read" }))).toContain(s.checkingAccess);
    Object.assign(auth, { meLoaded: true });
    expect(html(createElement(Locked, { need: "logs.read" }))).toContain(s.lockedSee);
  });
});

describe("一块数据", () => {
  it("集群列表没取到：不说还没有集群；取到了是空的才说", () => {
    Object.assign(cluster, { listFailed: true });
    Object.assign(link, { down: true });
    expect(block(query({}))).toContain(s.connection.title);
    expect(block(query({}))).not.toContain(s.noClusterTitle);
    Object.assign(cluster, { listFailed: false, listLoaded: true });
    Object.assign(link, { down: false });
    expect(block(query({}))).toContain(s.noClusterTitle);
  });

  it("断着、还没有数据：说连不上，不给「重试」；没断时照旧说没取到", () => {
    Object.assign(cluster, { currentClusterId: "prod", listLoaded: true });
    const failed = query({ isPending: false, isError: true, error: new AxiosError("x", "ERR_NETWORK") });
    expect(block(failed)).toContain(s.loadFailed);
    Object.assign(link, { down: true });
    expect(block(failed)).toContain(s.connection.title);
    expect(block(failed)).not.toContain(s.loadFailed);
  });

  it("有上一份数据、刷新失败：照样显示，写明是几点取到的；断着时由顶上那条统一说，不在每块各写一遍", () => {
    Object.assign(cluster, { currentClusterId: "prod", listLoaded: true });
    const stale = query({ data: "上一份", isPending: false, isRefetchError: true, dataUpdatedAt: new Date(2026, 0, 2, 8, 5).getTime() });
    expect(block(stale)).toContain("上一份");
    expect(block(stale)).toContain("01-02 08:05");
    Object.assign(link, { down: true, lastOkAt: new Date(2026, 0, 2, 8, 5).getTime() });
    expect(block(stale)).toContain("上一份");
    expect(block(stale)).not.toContain("08:05");
    expect(html(createElement(ConnectionBanner))).toContain("01-02 08:05");
  });
});
