import { describe, expect, it } from "vitest";
import { ERROR_STATES, ERROR_STATE_TONE, errorStateTone, bucketTimes, errorAskDraft, errorSubline, errorTitle } from "./format";

describe("错误页的展示映射", () => {
  it("分桶的起点：后端给的起点加 i 个桶宽", () => {
    expect(bucketTimes("2026-12-01T02:00:00Z", 1800, 3)).toEqual(["2026-12-01T02:00:00.000Z", "2026-12-01T02:30:00.000Z", "2026-12-01T03:00:00.000Z"]);
    expect(bucketTimes("2026-12-01T02:00:00Z", 60, 0)).toEqual([]);
  });
  it("每个状态都有颜色", () => {
    for (const s of ERROR_STATES) expect(ERROR_STATE_TONE[s]).toBeDefined();
  });
});

const words = { call: "调用 {peer}：{operation}", callHidden: "调用别人：{operation}", callPathHidden: "调用别人（{method}，路径登录后可见）", callPathHiddenNoMethod: "调用别人（路径登录后可见）", status: "状态码 {code}" };
const own = { type: "", operation: "GET /api/tracks/{id}", operationHidden: false, method: "GET", call: false, peer: "", statusCode: 500 };
const call = { type: "", operation: "POST /media.v1.AlbumService/GetByID", operationHidden: false, method: "POST", call: true, peer: "media.shop.svc", statusCode: 404 };

describe("一种错误的名字", () => {
  it("没有类型时标题是出错的地方，不写「未标类型」", () => {
    expect(errorTitle(own, words)).toBe("GET /api/tracks/{id}");
    expect(errorTitle(call, words)).toBe("调用 media.shop.svc：POST /media.v1.AlbumService/GetByID");
    expect(errorTitle({ ...call, peer: "" }, words)).toBe("调用别人：POST /media.v1.AlbumService/GetByID");
    expect(errorTitle({ ...call, type: "TimeoutError" }, words)).toBe("TimeoutError");
  });
  it("被调的路径隐去时只写方法", () => {
    const hidden = { ...call, operation: "", operationHidden: true, peer: "" };
    expect(errorTitle(hidden, words)).toBe("调用别人（POST，路径登录后可见）");
    expect(errorTitle({ ...hidden, method: "" }, words)).toBe("调用别人（路径登录后可见）");
    expect(errorSubline(hidden, words)).toBe("状态码 404");
  });
  it("下面那一行：类型做标题时补出错的地方，再接状态码与信息", () => {
    expect(errorSubline(call, words, "not found")).toBe("状态码 404 · not found");
    expect(errorSubline({ ...call, type: "TimeoutError", statusCode: 0 }, words)).toBe("调用 media.shop.svc：POST /media.v1.AlbumService/GetByID");
    expect(errorSubline({ ...own, statusCode: 0 }, words)).toBe("");
  });
});

describe("错误详情「问 AtlHyper」带上这个错误", () => {
  it("有类型时问类型与接口；没有类型时问出错的地方", () => {
    const tpl = "{service} 的「{type}」错误（{operation}）是怎么回事？";
    const noType = "{service} 在 {operation} 出的错是怎么回事？";
    expect(errorAskDraft({ ...own, service: "checkout", type: "TimeoutError", operation: "POST /pay" }, tpl, noType, words)).toBe("checkout 的「TimeoutError」错误（POST /pay）是怎么回事？");
    expect(errorAskDraft({ ...call, service: "gateway" }, tpl, noType, words)).toBe("gateway 在 调用 media.shop.svc：POST /media.v1.AlbumService/GetByID 出的错是怎么回事？");
  });
});

describe("errorStateTone", () => {
  it("调用方的问题新出现、变多也不上色；服务端的照旧", () => {
    expect(errorStateTone("new", "client")).toBe("");
    expect(errorStateTone("rising", "client")).toBe("");
    expect(errorStateTone("new", "server")).toBe("crit");
    expect(errorStateTone("rising", "server")).toBe("warn");
  });
});
