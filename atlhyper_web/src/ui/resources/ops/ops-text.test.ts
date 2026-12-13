import { AxiosError, AxiosHeaders } from "axios";
import { describe, expect, it, vi } from "vitest";
import { opsZh } from "@/i18n/locales/ui-ops-zh";
import { resourcesZh } from "@/i18n/locales/ui-resources-zh";
import { opsFailure, previewPhraseText } from "./ops-text";

const httpError = (status: number, code?: string) =>
  new AxiosError("x", "ERR", undefined, undefined, { status, statusText: "", headers: {}, config: { headers: new AxiosHeaders() }, data: { error: "后端的中文原因", code } });

describe("previewPhraseText", () => {
  it("按代码套模板，小写类型换成类型名", () => {
    expect(previewPhraseText({ code: "preview.only_instance", params: { kind: "statefulset", name: "db" } }, opsZh.warnings, resourcesZh.kinds)).toBe(
      "它是 StatefulSet db 唯一的实例，重启期间这个服务不可用。",
    );
    expect(previewPhraseText({ code: "preview.replicas_now", params: { value: 3, ready: 2 } }, opsZh.facts, resourcesZh.kinds)).toBe("现在应有 3 个，2 个就绪");
  });

  it("没有模板的代码不显示", () => {
    const spy = vi.spyOn(console, "error").mockImplementation(() => {});
    expect(previewPhraseText({ code: "preview.pods_on_node", params: { count: 1 } }, opsZh.warnings, resourcesZh.kinds)).toBeNull();
    spy.mockRestore();
  });
});

describe("opsFailure", () => {
  it("只看状态码", () => {
    expect(opsFailure(httpError(400))).toBe("invalid");
    expect(opsFailure(httpError(403))).toBe("forbidden");
    expect(opsFailure(httpError(503))).toBe("offline");
    expect(opsFailure(httpError(504))).toBe("timeout");
    expect(opsFailure(httpError(500))).toBe("unknown");
    expect(opsFailure(new Error("x"))).toBe("unknown");
  });

  it("Agent 执行失败时按类别（code）给原因", () => {
    expect(opsFailure(httpError(502, "forbidden"))).toBe("agentForbidden");
    expect(opsFailure(httpError(504, "timeout"))).toBe("agentTimeout");
    expect(opsFailure(httpError(503, "unavailable"))).toBe("agentUnavailable");
    expect(opsFailure(httpError(502, "rejected"))).toBe("agentRejected");
    expect(opsFailure(httpError(502, "failed"))).toBe("agentFailed");
    expect(opsFailure(httpError(502, "不认识"))).toBe("agentFailed");
    expect(opsFailure(httpError(400, "invalid_params"))).toBe("invalid");
  });

  it("指令历史写不进（history_unavailable）：说没下发、集群没有改动，不说集群不在线", () => {
    expect(opsFailure(httpError(503, "history_unavailable"))).toBe("notRecorded");
    expect(opsFailure(httpError(503, "upstream_unavailable"))).toBe("offline");
    expect(opsFailure(httpError(503, "cluster_offline"))).toBe("offline");
  });
});
