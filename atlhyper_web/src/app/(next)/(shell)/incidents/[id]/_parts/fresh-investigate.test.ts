/**
 * 事件页「AtlHyper 的调查」那一栏的「重新调查」（不带说明）：点了以空说明发起（请求体里没有 note），
 * 没有 ai.analyze 时不显示，发起中禁用并显示进行中。组件用服务端渲染出 HTML 看，点击取渲染时交给按钮的 onClick。
 */
import { createElement, type ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { zh } from "@/i18n/locales/zh";

const state = vi.hoisted(() => ({
  allowed: true,
  pending: false,
  mutate: vi.fn(),
  clicks: [] as Array<() => void>,
}));

vi.mock("@/i18n/context", () => ({ useI18n: () => ({ t: zh, language: "zh" }) }));
vi.mock("@/hooks/useCan", () => ({ useCan: () => (perm: string) => state.allowed && perm === "ai.analyze" }));
vi.mock("@tanstack/react-query", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@tanstack/react-query")>()),
  useMutation: () => ({ mutate: state.mutate, isPending: state.pending }),
}));
vi.mock("@/ui/primitives/basic", () => ({
  Btn: ({ children, onClick, disabled, title }: { children: ReactNode; onClick?: () => void; disabled?: boolean; title?: string }) => {
    if (onClick) state.clicks.push(onClick);
    return createElement("button", { disabled, title }, children);
  },
}));
vi.mock("sonner", () => ({ toast: Object.assign(vi.fn(), { error: vi.fn() }) }));

const request = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock("@/api/request", () => request);

import { triggerAnalysisMutation } from "@/queries/aiops-ai";
import { FreshInvestigateButton } from "./FreshInvestigateButton";

const s = zh.ui.incidents.investigation;

function render(): string {
  state.clicks = [];
  return renderToStaticMarkup(createElement(FreshInvestigateButton, { id: "inc-1" }));
}

describe("重新调查（不带说明）", () => {
  beforeEach(() => {
    state.allowed = true;
    state.pending = false;
    state.mutate.mockReset();
    request.post.mockReset();
  });

  it("点了以空说明发起：交给发起调查的变量为空，发出的请求体里没有 note", async () => {
    const html = render();
    expect(html).toContain(s.fresh);
    expect(html).toContain(s.freshHint);
    expect(state.clicks).toHaveLength(1);
    state.clicks[0]();
    expect(state.mutate).toHaveBeenCalledTimes(1);
    const note = state.mutate.mock.calls[0][0];
    expect(note).toBeUndefined();
    // 同一个变量经发起调查的取数描述发出去：请求体只有事件编号
    request.post.mockResolvedValue({ data: { message: "ok", alreadyRunning: false } });
    const fn = triggerAnalysisMutation("inc-1").mutationFn as (n?: string) => Promise<unknown>;
    await fn(note);
    expect(request.post.mock.calls[0]).toEqual(["/api/v2/aiops/ai/analyze", { incidentId: "inc-1" }]);
  });

  it("没有 ai.analyze 时不显示", () => {
    state.allowed = false;
    expect(render()).toBe("");
    expect(state.clicks).toHaveLength(0);
  });

  it("发起中禁用并显示进行中", () => {
    state.pending = true;
    const html = render();
    expect(html).toContain("disabled");
    expect(html).toContain(zh.ui.common.working);
    expect(html).not.toContain(`>${s.fresh}<`);
  });

  it("阳性对照：没在发起时可以点", () => {
    expect(render()).not.toContain("disabled");
  });
});
