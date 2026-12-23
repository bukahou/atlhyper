import { describe, expect, it } from "vitest";
import ts from "typescript";
import { extractApiCalls, targetFilter } from "./api-calls.mjs";

// 内存里的小项目：axios 实例与全局 fetch 只给出签名，够类型检查器认出它们
const REQUEST = `
interface AxiosInstance {
  get(url: string, c?: object): unknown;
  post(url: string, d?: object): unknown;
  put(url: string, d?: object): unknown;
  delete(url: string, c?: object): unknown;
}
declare const instance: AxiosInstance;
const request: AxiosInstance = instance;
export const get = (url: string, params?: object) => request.get(url, { params });
export const post = (url: string, data?: object) => request.post(url, data);
export const put = (url: string, data?: object) => request.put(url, data);
export const del = (url: string, params?: object) => request.delete(url, { params });
`;

const GLOBALS = `
declare function fetch(url: string, init?: { method?: string }): unknown;
declare function encodeURIComponent(s: string): string;
interface Location { href: string; assign(url: string): void; replace(url: string): void }
declare const location: Location;
declare const window: { location: Location };
`;

function programOf(files: Record<string, string>): ts.Program {
  const options: ts.CompilerOptions = {
    noLib: true,
    target: ts.ScriptTarget.ES2020,
    module: ts.ModuleKind.ESNext,
    moduleResolution: ts.ModuleResolutionKind.Bundler,
    noEmit: true,
  };
  const host = ts.createCompilerHost(options);
  host.getSourceFile = (name, lang) => (files[name] !== undefined ? ts.createSourceFile(name, files[name], lang, true) : undefined);
  host.fileExists = (name) => files[name] !== undefined;
  host.readFile = (name) => files[name];
  host.directoryExists = (dir) => Object.keys(files).some((f) => f.startsWith(`${dir}/`));
  host.getDirectories = () => [];
  host.realpath = (p) => p;
  return ts.createProgram({ rootNames: Object.keys(files), options, host });
}

/** 前端目录 /w；页面放在 src/app/ 下才算用得到 */
function callsOf(api: string, page = "", extra: Record<string, string> = {}) {
  const program = programOf({
    "/w/src/globals.d.ts": GLOBALS,
    "/w/src/api/request.ts": REQUEST,
    "/w/src/api/things.ts": api,
    "/w/src/app/page.tsx": page,
    ...extra,
  });
  return extractApiCalls(program, targetFilter("/w"));
}

const brief = (r: ReturnType<typeof callsOf>) => r.calls.map((c) => `${c.method || "?"} ${c.path}`).sort();

describe("extractApiCalls", () => {
  it("经 request.ts 的 get/post/put/del 发的请求：方法按封装、查询串去掉、解析不出的一段写成 {}", () => {
    const r = callsOf(`
      import { get, post, put, del } from "./request";
      export const a = () => get("/api/v2/direct?x=1");
      export const b = (id: string) => get(\`/api/v2/items/\${encodeURIComponent(id)}\`);
      export const c = () => post("/api/v2/items", {});
      export const d = (id: string) => put(\`/api/v2/items/\${id}\`, {});
      export const e = (id: string) => del(\`/api/v2/items/\${id}\`);
    `);
    expect(brief(r)).toEqual([
      "DELETE /api/v2/items/{}",
      "GET /api/v2/direct",
      "GET /api/v2/items/{}",
      "POST /api/v2/items",
      "PUT /api/v2/items/{}",
    ]);
    expect(r.unresolved).toEqual([]);
    expect(r.calls.every((c) => c.how === "call")).toBe(true);
  });

  it("常量、对象表、返回路径的小函数、字面量联合类型都追到具体路径", () => {
    const r = callsOf(`
      import { get, post, put } from "./request";
      const BASE = "/api/v2/things";
      const DETAIL: Record<string, string> = { a: "/api/v2/a/detail", b: "/api/v2/b/detail" };
      type Scope = "infra" | "slo.domain";
      const base = (id: string) => \`/api/v2/incidents/\${encodeURIComponent(id)}/pm\`;
      export const c = () => post(BASE, {});
      export const d = (k: string) => get(DETAIL[k]);
      export const e = (s: Scope) => get(\`/api/v2/insights/\${s}\`);
      export const f = (id: string) => put(base(id), {});
      export const g = (id: string, step: "draft" | "skip") => post(\`\${base(id)}/\${step}\`, {});
    `);
    expect(brief(r)).toEqual([
      "GET /api/v2/a/detail",
      "GET /api/v2/b/detail",
      "GET /api/v2/insights/infra",
      "GET /api/v2/insights/slo.domain",
      "POST /api/v2/incidents/{}/pm/draft",
      "POST /api/v2/incidents/{}/pm/skip",
      "POST /api/v2/things",
      "PUT /api/v2/incidents/{}/pm",
    ]);
  });

  it("全局 fetch：方法读 init.method，没写是 GET，读不出是未知；前面拼的后端地址不算路径", () => {
    const r = callsOf(`
      const env = { apiUrl: "" as string };
      export const a = () => fetch(\`\${env.apiUrl}/api/v2/chat\`, { method: "POST" });
      export const b = () => fetch("/api/v2/plain");
      export const c = (m: string) => fetch("/api/v2/any", { method: m });
    `);
    expect(brief(r)).toEqual(["? /api/v2/any", "GET /api/v2/plain", "POST /api/v2/chat"]);
  });

  it("把地址原样转交给 fetch / get 的函数认作同一种请求，解析它的调用方", () => {
    const r = callsOf(`
      import { del } from "./request";
      const env = { apiUrl: "" as string };
      function postSession(path: string) { return fetch(\`\${env.apiUrl}\${path}\`, { method: "POST" }); }
      const remove = (url: string) => del(url);
      export const a = () => postSession("/api/v2/session/refresh");
      export const b = () => remove("/api/v2/things/1");
    `);
    expect(brief(r)).toEqual(["DELETE /api/v2/things/1", "POST /api/v2/session/refresh"]);
    expect(r.unresolved).toEqual([]);
  });

  it("没落到请求调用上的接口路径记为方法未知；类型里的路径、别的站点、导入路径不算", () => {
    const r = callsOf(`
      import type { X } from "@/api/x";
      type P = { "/api/v2/typed": X };
      export const loginUrl = (next: string) => \`/api/v2/oidc/start?next=\${encodeURIComponent(next)}\`;
      export const external = "https://example.com/api/v1/x";
    `);
    expect(r.calls.map((c) => [c.method, c.path, c.how])).toEqual([["", "/api/v2/oidc/start", "literal"]]);
  });

  it("整页跳转（location.assign / replace）按 GET 记；地址经返回路径的函数也追得到", () => {
    const r = callsOf(`
      export const loginUrl = (next: string) => \`/api/v2/oidc/start?next=\${encodeURIComponent(next)}\`;
      export const go = (next: string) => window.location.assign(loginUrl(next));
      export const swap = () => location.replace("/api/v2/oidc/other");
      export const notNav = { assign: (u: string) => u };
      export const plain = () => notNav.assign("/api/v2/not-navigation");
    `);
    expect(r.calls.filter((c) => c.how === "call").map((c) => [c.method, c.path])).toEqual([
      ["GET", "/api/v2/oidc/other"],
      ["GET", "/api/v2/oidc/start"],
    ]);
    expect(r.calls.some((c) => c.path === "/api/v2/oidc/start" && c.how === "literal")).toBe(false);
    expect(r.calls.filter((c) => c.path === "/api/v2/not-navigation").map((c) => c.how)).toEqual(["literal"]);
  });

  it("认出在发请求但地址解析不出接口路径的，列进 unresolved", () => {
    const r = callsOf(`
      import { get } from "./request";
      declare function pick(): string;
      export const a = () => get(pick());
    `);
    expect(r.calls).toEqual([]);
    expect(r.unresolved.map((u) => u.text)).toEqual(["pick()"]);
  });

  it("页面沿引用用得到的调用 reachable 为 true，没人用的函数里的调用为 false", () => {
    const r = callsOf(
      `
      import { get } from "./request";
      export const used = () => get("/api/v2/used");
      export const viaHook = () => get("/api/v2/via-hook");
      export const unused = () => get("/api/v2/unused");
      `,
      `import { useThing } from "../hooks/use-thing"; import { used } from "../api/things";
       export default function Page() { used(); useThing(); return null; }`,
      { "/w/src/hooks/use-thing.ts": `import { viaHook } from "../api/things"; export const useThing = () => viaHook();` },
    );
    const reach = Object.fromEntries(r.calls.map((c) => [c.path, c.reachable]));
    expect(reach).toEqual({ "/api/v2/unused": false, "/api/v2/used": true, "/api/v2/via-hook": true });
  });

  it("测试、演示数据、生成的类型、代理配置不算调用方", () => {
    const filter = targetFilter("/w");
    expect(filter("/w/src/api/pod.ts")).toBe("src/api/pod.ts");
    expect(filter("/w/src/api/pod.test.ts")).toBeNull();
    expect(filter("/w/src/mock/audit/data.ts")).toBeNull();
    expect(filter("/w/src/types/api.gen.ts")).toBeNull();
    expect(filter("/w/src/lib/backend-proxy.ts")).toBeNull();
    expect(filter("/w/src/app/api/v2/[...path]/route.ts")).toBeNull();
    expect(filter("/w/scripts/api-calls.mjs")).toBeNull();
  });
});
