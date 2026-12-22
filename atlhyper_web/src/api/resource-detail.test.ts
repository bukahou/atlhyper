import { describe, expect, it } from "vitest";
import { notCollectedOf } from "./resource-detail";

const collection = { state: "not_collected", lastSuccessAt: "2026-01-02T03:04:05Z", reason: null } as const;
const axiosError = (status: number, data: unknown) => ({ response: { status, data } });

describe("详情的 404：只按后端给的 code 分「对象不在了」与「这一类没采到」", () => {
  it("not_collected：取出这一类的采集情况", () => {
    expect(notCollectedOf(axiosError(404, { error: "x", code: "not_collected", collection }))).toEqual(collection);
  });

  it("not_found 不是没采到（阳性对照）", () => {
    expect(notCollectedOf(axiosError(404, { error: "x", code: "not_found" }))).toBeNull();
  });

  it("没带 collection、不是请求错误：不当成没采到", () => {
    expect(notCollectedOf(axiosError(404, { error: "x", code: "not_collected" }))).toBeNull();
    expect(notCollectedOf(new Error("boom"))).toBeNull();
    expect(notCollectedOf(null)).toBeNull();
  });
});
