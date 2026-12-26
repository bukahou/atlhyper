import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http";
import { gzipSync } from "node:zlib";
import { afterEach, describe, expect, it, vi } from "vitest";
import { forwardToBackend } from "./backend-proxy";

let server: Server | undefined;

/** 起一个真的后端，返回它的地址 */
async function backend(handle: (req: IncomingMessage, res: ServerResponse) => void): Promise<string> {
  server = createServer(handle);
  await new Promise<void>((ready) => server!.listen(0, "127.0.0.1", ready));
  return `http://127.0.0.1:${(server.address() as { port: number }).port}`;
}

const page = (path: string, init?: RequestInit) => new Request(`https://ops.example.com${path}`, { ...init, duplex: "half" } as RequestInit);
const text = (req: IncomingMessage) => new Promise<string>((done) => {
  let body = "";
  req.on("data", (c) => (body += c)).on("end", () => done(body));
});

afterEach(async () => {
  vi.restoreAllMocks();
  server?.closeAllConnections();
  await new Promise((closed) => (server ? server.close(closed) : closed(null)));
  server = undefined;
});

describe("forwardToBackend", () => {
  it("方法、编码过的路径、查询串、请求体、请求头照原样；只管一段连接的头不带", async () => {
    const url = await backend(async (req, res) => {
      res.setHeader("Content-Type", "application/json");
      res.end(JSON.stringify({ method: req.method, url: req.url, headers: req.headers, body: await text(req) }));
    });
    const res = await forwardToBackend(
      page("/api/v2/entities/shop%2Fservice%2Fcheckout?q=%E4%B8%AD&q=2&empty=", {
        method: "PUT", body: '{"a":1}', headers: { Authorization: "Bearer placeholder", "X-Atl": "1", TE: "trailers", "Sec-Fetch-Site": "same-origin", "CF-Connecting-IP": "203.0.113.9" },
      }),
      url,
    );
    const seen = await res.json();
    expect(seen).toMatchObject({ method: "PUT", url: "/api/v2/entities/shop%2Fservice%2Fcheckout?q=%E4%B8%AD&q=2&empty=", body: '{"a":1}' });
    expect(seen.headers).toMatchObject({ authorization: "Bearer placeholder", "x-atl": "1", "sec-fetch-site": "same-origin", "cf-connecting-ip": "203.0.113.9" });
    expect(seen.headers.te).toBeUndefined();
    expect(seen.headers.host).toBe(new URL(url).host);
  });

  it("状态码、多个 Cookie、跳转原样交给浏览器；出错的回应也是", async () => {
    const url = await backend((req, res) => {
      if (req.url === "/api/v2/login") res.writeHead(302, { Location: "https://idp.example.com/auth", "Set-Cookie": ["a=1; HttpOnly", "b=2; Expires=Wed, 21 Oct 2037 07:28:00 GMT"] }).end();
      else if (req.url === "/api/v2/none") res.writeHead(204).end();
      else res.writeHead(503, { "Content-Type": "application/json" }).end('{"error":"busy"}');
    });
    const redirect = await forwardToBackend(page("/api/v2/login"), url);
    expect([redirect.status, redirect.headers.get("location"), redirect.headers.getSetCookie()]).toEqual([302, "https://idp.example.com/auth", ["a=1; HttpOnly", "b=2; Expires=Wed, 21 Oct 2037 07:28:00 GMT"]]);
    expect((await forwardToBackend(page("/api/v2/none"), url)).status).toBe(204);
    const failed = await forwardToBackend(page("/api/v2/other"), url);
    expect([failed.status, await failed.text()]).toEqual([503, '{"error":"busy"}']);
  });

  it("流式回答来一句转一句、不压缩；浏览器断开后后端那边也停下", async () => {
    let sendSecond = () => {};
    let closed = () => {};
    const backendClosed = new Promise<void>((resolve) => (closed = resolve));
    const url = await backend((_req, res) => {
      res.writeHead(200, { "Content-Type": "text/event-stream" });
      res.write("data: 1\n\n");
      sendSecond = () => res.write("data: 2\n\n");
      res.on("close", closed);
    });
    const browser = new AbortController();
    const res = await forwardToBackend(page("/api/v2/ai/chat", { headers: { "Accept-Encoding": "gzip" }, signal: browser.signal }), url);
    const reader = res.body!.pipeThrough(new TextDecoderStream()).getReader();
    expect((await reader.read()).value).toBe("data: 1\n\n"); // 第二句还没发出来就已经收到第一句
    sendSecond();
    expect((await reader.read()).value).toBe("data: 2\n\n");
    expect(res.headers.get("content-encoding")).toBeNull();
    browser.abort();
    await expect(reader.read()).rejects.toThrow();
    await backendClosed;
  });

  it("大的 JSON 压缩后发，解开与原来一样；小的、浏览器不收 gzip 的不压缩；后端自己压过的也对得上", async () => {
    const big = JSON.stringify(Array.from({ length: 500 }, (_, i) => ({ name: `checkout-${i}` })));
    const url = await backend((req, res) => {
      res.setHeader("Content-Type", "application/json");
      if (req.url === "/api/v2/zipped") res.setHeader("Content-Encoding", "gzip").end(gzipSync(big));
      else res.end(req.url === "/api/v2/big" ? big : "{}");
    });
    const get = (path: string, encoding: string) => forwardToBackend(page(path, { headers: { "Accept-Encoding": encoding } }), url);
    for (const path of ["/api/v2/big", "/api/v2/zipped"]) {
      const res = await get(path, "gzip, br");
      expect([res.headers.get("content-encoding"), res.headers.get("vary"), res.headers.get("content-length")]).toEqual(["gzip", "accept-encoding", null]);
      expect(await new Response(res.body!.pipeThrough(new DecompressionStream("gzip"))).text()).toBe(big);
      const plain = await get(path, "identity");
      expect([plain.headers.get("content-encoding"), await plain.text()]).toEqual([null, big]);
    }
    expect((await get("/api/v2/small", "gzip")).headers.get("content-encoding")).toBeNull();
  });

  it("连不上、迟迟不回应：回纯文字的 502，日志不写查询串", async () => {
    const log = vi.spyOn(console, "error").mockImplementation(() => {});
    const stopped = await backend(() => {});
    await new Promise((closed) => server!.close(closed));
    const unreachable = await forwardToBackend(page("/api/github/callback?code=placeholder"), stopped);
    expect([unreachable.status, unreachable.headers.get("content-type")]).toEqual([502, "text/plain"]);
    const silent = await backend(() => {});
    expect((await forwardToBackend(page("/api/v2/slow"), silent, 50)).status).toBe(502);
    expect(log).toHaveBeenCalledTimes(2);
    expect(log.mock.calls.flat().map(String).join()).not.toContain("placeholder");
  });
});
