/**
 * 顶栏「数据有多新」与它的弹层按后端给的状态码分开说：K8s 时钟超前、还没有数据、请求失败或还没取到（更新状态未知）、
 * 没有新数据（没有请求）各有自己的说法（中日文），请求失败时不拿上一次的结果说「指标在更新」。组件用服务端渲染出 HTML 看。
 */
import { createElement, type ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, describe, expect, it, vi } from "vitest";
import { uiZh } from "@/i18n/locales/ui-zh";
import { uiJa } from "@/i18n/locales/ui-ja";
import { zh } from "@/i18n/locales/zh";

type Status = "live" | "idle" | "stale" | "absent" | "clock_skew" | "silent" | "not_installed";
const state = vi.hoisted(() => ({ ja: false, isError: false, data: undefined as unknown }));

vi.mock("@/i18n/context", async () => {
  const { uiZh: zh } = await import("@/i18n/locales/ui-zh");
  const { uiJa: ja } = await import("@/i18n/locales/ui-ja");
  const { zh: full } = await import("@/i18n/locales/zh");
  return { useI18n: () => ({ t: { ...full, ui: state.ja ? ja : zh }, language: state.ja ? "ja" : "zh" }) };
});
vi.mock("@/hooks/useCurrentCluster", () => ({ useCurrentCluster: () => ({ clusterId: "cluster-a" }) }));
vi.mock("@/ui/overlays/Popover", () => ({
  PopoverButton: ({ children }: { children: ReactNode }) => createElement("span", null, children),
  Popover: ({ children }: { children: ReactNode }) => createElement("div", null, children),
}));
vi.mock("./range-lock", () => ({ useRangeLockReason: () => null }));
vi.mock("./EnvSwitch", () => ({ EnvSwitch: () => null }));
vi.mock("./crumbs", () => ({ useCurrentCrumbs: () => [] }));
vi.mock("@tanstack/react-query", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@tanstack/react-query")>()),
  useQuery: () => ({ isError: state.isError, data: state.data, dataUpdatedAt: 0 }),
}));

import { Topbar } from "./Topbar";
import { FreshPop } from "./pops";
import { clusterClockText } from "./fresh-text";

const at = new Date(Date.now() - 30_000).toISOString();
const ahead = new Date(Date.now() + 10 * 60_000).toISOString();
function freshness(k8s: Status, extra: { signal: string; status: Status; lastDataAt?: string }[] = []) {
  const k8sAt = k8s === "absent" ? undefined : k8s === "clock_skew" ? ahead : at;
  return {
    headline: { status: k8s, at: k8sAt ?? null },
    signals: [{ signal: "k8s", status: k8s, lagSeconds: 0, ...(k8sAt ? { lastDataAt: k8sAt } : {}) }, ...extra.map((x) => ({ lagSeconds: 0, ...x }))],
    collectorHealthy: true,
    earliestAt: null,
    earliestReason: "",
    clockBehindSeconds: null as number | null,
    intake: null,
  };
}
const bar = () => renderToStaticMarkup(createElement(Topbar, { onMenu: vi.fn(), onPalette: vi.fn() }));
const pop = () => renderToStaticMarkup(createElement(FreshPop, { anchor: null, onClose: vi.fn() }));

afterEach(() => {
  state.ja = state.isError = false;
  state.data = undefined;
});

describe.each([false, true])("顶栏与弹层（日文 %s）", (ja) => {
  const text = ja ? uiJa : uiZh;
  it("K8s 时钟超前：明说数据时刻超前，不说实时", () => {
    state.ja = ja;
    state.data = freshness("clock_skew");
    expect(bar()).toContain(text.shell.clockAhead);
    expect(pop()).toContain(text.pops.clockAhead);
  });
  it("集群的时钟与主控差几分钟：照样说多久前更新，点变黄；弹层写慢还是快、差多少", () => {
    state.ja = ja;
    state.data = { ...freshness("live"), clockBehindSeconds: 330 };
    expect(bar()).toContain("var(--warn-fill)");
    expect(pop()).toContain(clusterClockText({ behind: true, seconds: 330 }, text.pops, text.incidents.duration));
    state.data = { ...freshness("live"), clockBehindSeconds: -180 };
    expect(pop()).toContain(clusterClockText({ behind: false, seconds: 180 }, text.pops, text.incidents.duration));
    state.data = freshness("live");
    expect(bar()).not.toContain("var(--warn-fill)");
  });
  it("请求失败（还留着上一次的结果）：更新状态未知，弹层说取不到、不说指标在更新", () => {
    state.ja = ja;
    state.isError = true;
    state.data = freshness("live");
    expect(bar()).toContain(text.shell.liveUnknown);
    const p = pop();
    expect(p).toContain(text.pops.freshFailed);
    expect(p).toContain(text.pops.collectorUnknown);
    expect(p).not.toContain(`<em>${text.pops.collectorUp}</em>`);
  });
  it("没有装遥测：各信号与采集写没有装，不标黄标红；K8s 照常", () => {
    state.ja = ja;
    state.data = { ...freshness("live", ["metrics", "traces", "logs", "slo"].map((signal) => ({ signal, status: "not_installed" as const }))), collectorHealthy: false };
    const p = pop();
    expect(p.split(text.pops.notInstalled).length - 1).toBe(5);
    expect(p).not.toContain("dot warn");
    expect(p).not.toContain("dot crit");
    expect(p).not.toContain(`<em>${text.pops.collectorDown}</em>`);
    expect(p).not.toContain(`<em>${text.pops.freshNever}</em>`);
  });
  it("请求失败：各信号行也写未知，不按上一次的结果给绿点与「多久前」", () => {
    state.ja = ja;
    state.isError = true;
    state.data = freshness("live", [{ signal: "traces", status: "idle", lastDataAt: at }]);
    const p = pop();
    expect(p.split(`<em>${text.pops.signalUnknown}</em>`).length - 1).toBe(2);
    expect(p).not.toContain(text.pops.quiet);
    expect(p).not.toContain('class="dot ok"');
    // 对照：请求成功时同样的数据按各自的状态写
    state.isError = false;
    const ok = pop();
    expect(ok).not.toContain(`<em>${text.pops.signalUnknown}</em>`);
    expect(ok).toContain(text.pops.quiet);
  });
  it("还没取到：更新状态未知，不说实时；K8s 还没有数据：说还没有数据", () => {
    state.ja = ja;
    expect(bar()).toContain(text.shell.liveUnknown);
    expect(bar()).not.toContain(text.shell.live.split(" ")[0] + " ·");
    state.data = freshness("absent");
    expect(bar()).toContain(text.shell.liveNever);
  });
  it("没有新数据（安静、没有请求）：弹层写明；断流照旧写可能断了", () => {
    state.ja = ja;
    state.data = freshness("live", [{ signal: "traces", status: "idle", lastDataAt: at }, { signal: "logs", status: "silent", lastDataAt: at }]);
    const p = pop();
    expect(p).toContain(text.pops.quiet);
    expect(p).toContain(text.pops.logsSilent);
  });
  it("存储还没就绪、不知道最后是什么时候：写连不上数据源、标黄，不说成还没有数据", () => {
    state.ja = ja;
    state.data = { ...freshness("live", [{ signal: "metrics", status: "stale" }, { signal: "traces", status: "stale" }]), collectorHealthy: false };
    const p = pop();
    expect(p.split(zh.observeFailure.unavailable).length - 1).toBe(2);
    expect(p).toContain("dot warn");
    expect(p).not.toContain(`<em>${text.pops.freshNever}</em>`);
  });
  it("对照：K8s 正常：实时 · 多久前更新；指标在更新", () => {
    state.ja = ja;
    state.data = freshness("live");
    expect(bar()).not.toContain(text.shell.liveUnknown);
    expect(pop()).toContain(`<em>${text.pops.collectorUp}</em>`);
  });
});
