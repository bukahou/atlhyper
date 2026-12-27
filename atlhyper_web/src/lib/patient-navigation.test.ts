import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { patientNavigation } from "./patient-navigation";

/** Next 换页那一次取数与提前取的样子（next/dist/client/components/router-reducer/fetch-server-response.js） */
const NAVIGATION: RequestInit = { headers: { rsc: "1" }, credentials: "same-origin", priority: "auto" };
const PREFETCH: RequestInit = { ...NAVIGATION, priority: "low" };

const refused = () => Promise.reject(new TypeError("Failed to fetch"));
const answer = (status: number) => Promise.resolve(new Response("x", { status }));

describe("换页时主控正停着", () => {
  const onLost = vi.fn();
  beforeEach(() => void vi.useFakeTimers());
  afterEach(() => {
    vi.useRealTimers();
    onLost.mockReset();
  });

  it("等到它回来再接着换，每次取不到都报一声；网关替它回的 502 / 503 / 504 也算", async () => {
    const send = vi.fn().mockImplementationOnce(refused).mockImplementationOnce(() => answer(503)).mockImplementationOnce(() => answer(502)).mockImplementation(() => answer(200));
    const page = patientNavigation(send, onLost)("/errors.txt", NAVIGATION);
    await vi.advanceTimersByTimeAsync(30_000);
    expect((await page).status).toBe(200);
    expect([send.mock.calls.length, onLost.mock.calls.length]).toEqual([4, 3]);
    expect(send).toHaveBeenLastCalledWith("/errors.txt", NAVIGATION);
  });

  it("主控自己回的（没有这一页、出错）照原样交回去", async () => {
    for (const status of [200, 404, 500]) {
      const send = vi.fn(() => answer(status));
      expect((await patientNavigation(send, onLost)("/x.txt", NAVIGATION)).status).toBe(status);
      expect(send).toHaveBeenCalledTimes(1);
    }
    expect(onLost).not.toHaveBeenCalled();
  });

  it("又点了别的页：前一次不再等", async () => {
    const send = vi.fn(refused);
    const fetchPage = patientNavigation(send, onLost);
    void fetchPage("/errors.txt", NAVIGATION);
    await vi.advanceTimersByTimeAsync(4_000);
    void fetchPage("/services.txt", NAVIGATION);
    await vi.advanceTimersByTimeAsync(1_000);
    send.mockClear();
    await vi.advanceTimersByTimeAsync(9_000);
    expect(send.mock.calls.map((c) => (c as unknown[])[0])).toEqual(["/services.txt", "/services.txt", "/services.txt"]);
  });

  it("提前取的、接口请求不管：取不到就是取不到", async () => {
    const fetchPage = patientNavigation(refused, onLost);
    await expect(fetchPage("/errors.txt", PREFETCH)).rejects.toThrow(TypeError);
    await expect(fetchPage("/api/v2/errors")).rejects.toThrow(TypeError);
    await expect(fetchPage("/errors", { method: "HEAD" })).rejects.toThrow(TypeError);
    expect(onLost).not.toHaveBeenCalled();
  });
});
