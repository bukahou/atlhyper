/** 网页服务自己的行为：响应头、把接口请求转给后端、缺配置时不启动。直接发请求，不经浏览器里的假后端 */
import { connect } from "node:net";
import { expect, test } from "@playwright/test";
import { paths } from "@/ui/paths";
import { startStandalone, startWebServer, type WebServer } from "./support/web-server";

const SAFETY_HEADERS = {
  "content-security-policy": "frame-ancestors 'none'; object-src 'none'; base-uri 'self'; img-src 'self' data: blob:; connect-src 'self'",
  "x-frame-options": "DENY",
  "x-content-type-options": "nosniff",
  "referrer-policy": "same-origin",
  "strict-transport-security": "max-age=15552000",
};

test.describe.configure({ mode: "serial" });

let web: WebServer;
test.beforeAll(async () => {
  web = await startWebServer((req, res) => {
    if (req.url === "/api/v2/ai/chat") {
      res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-cache" });
      res.write("data: first\n\n");
      return void setTimeout(() => res.end("data: last\n\n"), 1_500);
    }
    if (req.url === "/api/v2/ai/chat?cut=1") {
      res.writeHead(200, { "Content-Type": "text/event-stream" });
      res.write("data: first\n\n");
      return void setTimeout(() => res.destroy(), 200); // 主控答到一半没了
    }
    if (req.url === "/api/v2/auth/oidc/login") return void res.writeHead(302, { Location: "https://idp.example.com/auth", "Set-Cookie": "state=placeholder; HttpOnly" }).end();
    if (req.url === "/api/v2/export") return void res.writeHead(200, { "Content-Type": "application/gzip", "Content-Disposition": 'attachment; filename="profile.pb.gz"' }).end("bytes");
    res.writeHead(200, { "Content-Type": "application/json" }).end(JSON.stringify({ url: req.url }));
  });
});
test.afterAll(() => web.stop());

for (const path of [paths.home(), paths.login(), "/auth/callback", "/auth/github/callback", "/theme-boot.js", "/no-such-page", "/api/v2/auth/me", "/api/github/connection"]) {
  test(`响应头：${path}`, async ({ request }) => {
    const headers = (await request.get(web.url + path)).headers();
    expect(headers).toMatchObject(SAFETY_HEADERS);
    expect(Object.keys(headers).filter((h) => h === "x-powered-by" || h.startsWith("x-middleware"))).toEqual([]);
  });
}

test("接口请求照原样转给后端；登录跳转与附件下载不被改动", async ({ request }) => {
  const res = await request.get(`${web.url}/api/v2/entities/shop%2Fcheckout?q=%E4%B8%AD&q=2`);
  expect(await res.json()).toEqual({ url: "/api/v2/entities/shop%2Fcheckout?q=%E4%B8%AD&q=2" });

  const login = await request.get(`${web.url}/api/v2/auth/oidc/login`, { maxRedirects: 0 });
  expect([login.status(), login.headers().location, login.headers()["set-cookie"]]).toEqual([302, "https://idp.example.com/auth", "state=placeholder; HttpOnly"]);

  const file = await request.get(`${web.url}/api/v2/export`);
  expect([file.headers()["content-disposition"], await file.text()]).toEqual(['attachment; filename="profile.pb.gz"', "bytes"]);
});

test("流式回答来一句转一句，不攒到最后", async () => {
  const { hostname, port } = new URL(web.url);
  const firstSentenceAfter = await new Promise<number>((resolve, reject) => {
    const started = Date.now();
    const socket = connect(Number(port), hostname, () => socket.write(`GET /api/v2/ai/chat HTTP/1.1\r\nHost: ${hostname}\r\nAccept-Encoding: gzip, br\r\nConnection: close\r\n\r\n`));
    let received = "";
    socket.on("data", (chunk) => {
      received += chunk;
      if (received.includes("data: first")) resolve(Date.now() - started);
    });
    socket.on("end", () => reject(new Error(`结束了也没读到第一句：${received}`)));
    socket.on("error", reject);
  });
  expect(firstSentenceAfter).toBeLessThan(1_000);
});

test("流式回答中途断了：断开原样传给浏览器，不当成正常结束", async () => {
  const res = await fetch(`${web.url}/api/v2/ai/chat?cut=1`);
  const reader = res.body!.getReader();
  expect(new TextDecoder().decode((await reader.read()).value)).toBe("data: first\n\n");
  await expect(reader.read()).rejects.toThrow();
});

test("设计规范页在正式环境里是 404；测试用的那一份打得开", async ({ request }) => {
  expect((await request.get(web.url + paths.kit())).status()).toBe(404);
  expect((await request.get(paths.kit())).status()).toBe(200);
});

test("问得到现在提供网页的是哪一版，不缓存", async ({ request }) => {
  const res = await request.get(`${web.url}/web-version`);
  expect([await res.json(), res.headers()["cache-control"]]).toEqual([{ version: "local" }, "no-store"]);
});

test("没设 API_URL 就启动失败，写明缺什么", async () => {
  const { code, output } = await startStandalone({});
  expect(code, output).toBe(1);
  expect(output).toContain("启动失败：没有设置 API_URL");
});
