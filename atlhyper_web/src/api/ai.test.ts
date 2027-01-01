import { afterEach, describe, expect, it, vi } from "vitest";
import { deviceTimeZone } from "@/lib/format/time";
import { streamChat } from "./ai";

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("streamChat", () => {
  it("提问时带上设备的时区（IANA 名），回答里的时间按它写", async () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: false, status: 500 });
    vi.stubGlobal("fetch", fetchMock);
    await new Promise<void>((resolve) => {
      streamChat({ conversationId: 7, clusterId: "c1", message: "hi" }, () => {}, () => resolve(), () => resolve());
    });
    const body = JSON.parse(fetchMock.mock.calls[0][1].body as string);
    expect(body).toMatchObject({ conversationId: 7, clusterId: "c1", message: "hi", timeZone: deviceTimeZone() });
    expect(body.timeZone).not.toBe("");
  });
});
