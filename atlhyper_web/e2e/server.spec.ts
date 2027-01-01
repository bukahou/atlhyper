/** 主控给网页的规矩：响应头、压缩、缓存、旧地址、找不到的地址。直接问主控，不经浏览器里的假后端（页面怎么找、参数怎么填的细节在 Go 那边测） */
import { expect, test } from "@playwright/test";
import { paths } from "@/lib/paths";

const SAFETY_HEADERS = {
  "x-frame-options": "DENY",
  "x-content-type-options": "nosniff",
  "referrer-policy": "same-origin",
  "strict-transport-security": "max-age=15552000",
};
const POLICY = ["frame-ancestors 'none'", "object-src 'none'", "base-uri 'self'", "img-src 'self' data: blob:", "connect-src 'self'"];

for (const path of [paths.home(), paths.login(), paths.service("shop", "checkout"), "/auth/callback", "/auth/github/callback", "/theme-boot.js", "/no-such-page", "/overview", "/health", "/api/v2/auth/me", "/api/github/connection"]) {
  test(`响应头：${path}`, async ({ request }) => {
    const headers = (await request.get(path, { maxRedirects: 0 })).headers();
    expect(headers).toMatchObject(SAFETY_HEADERS);
    const policy = headers["content-security-policy"]!.split("; ");
    expect(policy).toEqual(expect.arrayContaining(POLICY));
    // 只许运行本站的文件与指纹对得上的内联脚本
    expect(policy.find((p) => p.startsWith("script-src"))).toMatch(/^script-src 'self'( 'sha256-[\w+/]+=*')*$/);
    expect(headers["content-security-policy"]).not.toContain("unsafe");
    expect(Object.keys(headers).filter((h) => h === "x-powered-by" || h === "server" || h.startsWith("x-nextjs"))).toEqual([]);
  });
}

test("接口由主控自己回，不当成网页", async ({ request }) => {
  const me = await request.get("/api/v2/auth/me");
  expect([me.status(), me.headers()["content-type"]]).toEqual([200, "application/json"]);
  const none = await request.get("/api/v2/no-such-thing");
  expect([none.status(), await none.text()]).toEqual([404, "404 page not found\n"]);
});

test("构建时压好的文件直接发；带哈希的一年不变，网页每次核对", async ({ request }) => {
  const page = await request.get(paths.services());
  const script = /src="(\/_next\/static\/[^"]+\.js)"/.exec(await page.text())![1]!;
  const file = await request.get(script);
  expect(file.headers()).toMatchObject({ "content-encoding": "gzip", "cache-control": "public, max-age=31536000, immutable", vary: "Accept-Encoding" });
  expect(page.headers()).toMatchObject({ "content-encoding": "gzip", "cache-control": "no-cache, no-transform" });
  const again = await request.get(paths.services(), { headers: { "If-None-Match": page.headers().etag! } });
  expect(again.status()).toBe(304);
});

test("换版之后旧网页来要旧文件：明确的 404，不给一整页网页", async ({ request }) => {
  const gone = await request.get("/_next/static/chunks/0000000000000000.js");
  expect([gone.status(), gone.headers()["content-type"], gone.headers()["cache-control"]]).toEqual([404, "text/plain; charset=utf-8", "no-store"]);
});

test("旧地址跳到新地址，查询串带上", async ({ request }) => {
  for (const [from, to] of [
    ["/aiops/incidents?incident=inc-1", "/incidents/inc-1?incident=inc-1"],
    ["/aiops/incidents", "/incidents"],
    ["/next/services/shop/checkout?tab=events", "/services/shop/checkout?tab=events"],
    ["/settings/github?code=a", "/settings/code?code=a&tab=github"],
    ["/services/", "/services"],
  ] as const) {
    const res = await request.get(from, { maxRedirects: 0 });
    expect([res.status(), res.headers().location], from).toEqual([308, to]);
  }
});

test("问得到现在提供网页的是哪一版，不缓存", async ({ request }) => {
  const res = await request.get("/web-version");
  expect([await res.json(), res.headers()["cache-control"]]).toEqual([{ version: "local" }, "no-store"]);
});
