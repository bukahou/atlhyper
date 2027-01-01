/**
 * 服务详情的接口表：接口统计没查到时说没查到，不写「没有接口」，也不写 0 个。
 */
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { zh } from "@/i18n/locales/zh";

vi.mock("@/i18n/context", () => ({ useI18n: () => ({ t: zh, language: "zh" }) }));
const { ServiceOperations, TopOperations } = await import("./ServiceOperations");

const service = { name: "checkout", namespace: "shop", env: "prod" };
const o = zh.ui.services.detail.operations;

describe("接口表", () => {
  it("没查到与真的没有分开写", () => {
    for (const shown of [
      (unread: boolean) => renderToStaticMarkup(createElement(ServiceOperations, { service, operations: [], unread })),
      (unread: boolean) => renderToStaticMarkup(createElement(TopOperations, { service, operations: [], unread, failing: [], href: "/x", className: "c7" })),
    ]) {
      expect(shown(true)).toContain(o.unread);
      expect(shown(true)).not.toContain(o.empty);
      expect(shown(true)).not.toContain("0 个");
      expect(shown(false)).toContain(o.empty);
    }
  });
});
