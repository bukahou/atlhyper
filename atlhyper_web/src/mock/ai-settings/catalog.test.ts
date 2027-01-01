/**
 * AI 设置页演示数据里的厂商清单与主控登记的同一份：拿主控录下来的那份响应逐项核对，厂商、型号一变这里就红。
 */
import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import type { ProviderListResponse } from "@/api/ai-provider";
import { mockProviderList } from "./data";

const recorded = readFileSync(path.resolve(__dirname, "../../../../atlhyper_master/api/gateway/handler/admin/testdata/vendor_catalog.golden"), "utf8");
const response = /^=== GET \/api\/v2\/ai\/providers → 200 ===\n(\{[\s\S]*?\n\})\n/.exec(recorded)?.[1] ?? "";
const registered = JSON.parse(response) as ProviderListResponse;

describe("AI 设置页的演示数据", () => {
  it("有哪几家、各家的型号、要不要密钥、还能不能新建、默认哪一家，与主控登记的一样", () => {
    expect(registered.models.length).toBeGreaterThan(3);
    expect(mockProviderList.models).toEqual(registered.models);
    expect(mockProviderList.defaultProvider).toBe(registered.defaultProvider);
  });

  it("演示的几个模型都在那家的清单里", () => {
    for (const p of mockProviderList.providers) {
      expect(registered.models.find((m) => m.provider === p.provider)?.models, p.name).toContain(p.model);
    }
  });
});
