/**
 * 假后端：在浏览器这一侧接住页面发往 /api 的请求，按 e2e/data 里固定的内容回。
 * 每个用例各有一份，互不影响；收到的请求与给出的回应都按规格核对，不符合的记进 problems，用例结束时必须为空。
 */
import type { BrowserContext, Route } from "@playwright/test";
import { checkRequest, checkResponse, matchRoute, successStatusOf, type MatchedRoute } from "./spec";
import { Broken, Failure, OtherVersion, type FakeRequest, type Handler, type Handlers, type RouteKey } from "./routes";

const API = /^\/api\//;
/** 对话的回答是一条事件流，规格里没有写它，单独回 */
const CHAT = "/api/v2/ai/chat";

export interface ReceivedCall {
  key: string;
  params: Record<string, string>;
  query: Record<string, string>;
  body: unknown;
}

export class FakeBackend {
  readonly problems: string[] = [];
  readonly calls: ReceivedCall[] = [];
  /** 回过的内容（JSON 原文连在一起）：查页面上的字是不是数据里本来就有的 */
  sent = "";
  /** 对话里答什么 */
  answerText = "Checkout slowed down after release 3.5.6.";
  /** 对话答到一半主控停了：只收到前面那一段，没有结束的标志，之后的请求也都连不上 */
  stopsWhileAnswering = false;
  /** 这个人能不能用这个接口：不能时给出后端回的失败（按身份设，见 viewer.ts） */
  admit: (route: MatchedRoute) => Failure | null = () => null;
  /** 按这个人的权限裁掉回应里的几处 */
  trim: (key: RouteKey, body: unknown) => unknown = (_, body) => body;
  /** 还没答完的请求数 */
  pending = 0;
  private readonly handlers: Map<string, Handler<RouteKey>>;
  private down: "api" | "all" | null = null;

  constructor(defaults: Handlers) {
    this.handlers = new Map(Object.entries(defaults) as [string, Handler<RouteKey>][]);
  }

  /** 换掉一个接口的回应（内容，或按请求算出内容的函数） */
  on<K extends RouteKey>(key: K, handler: Handler<K>): void {
    this.handlers.set(key, handler as Handler<RouteKey>);
  }

  /** 换成别的版本的主控：按 reshape 改每个接口的回应（返回 undefined 的照旧） */
  otherVersion(reshape: (key: RouteKey, body: unknown) => unknown): void {
    for (const [key, handler] of [...this.handlers]) {
      this.handlers.set(key, async (request) => {
        const reply = typeof handler === "function" ? await handler(request) : handler;
        const body = reply instanceof Failure || reply instanceof OtherVersion || reply instanceof Broken || reply === undefined ? undefined : reshape(key as RouteKey, reply);
        return body === undefined ? reply : new OtherVersion(body);
      });
    }
  }

  /** 接口连不上了；网页自己的文件还取得到（刚打开、接口还没答主控就停了） */
  stop(): void {
    this.down = "api";
  }

  /** 整个主控停了：网页自己的文件也取不到 */
  stopAll(): void {
    this.down = "all";
  }

  start(): void {
    this.down = null;
  }

  callsTo(key: RouteKey): ReceivedCall[] {
    return this.calls.filter((c) => c.key === key);
  }

  async attach(context: BrowserContext, origin: string): Promise<void> {
    await context.route("**/*", async (route) => {
      const url = new URL(route.request().url());
      if (url.origin !== origin) {
        this.problems.push(`页面请求了站外地址 ${url.origin}`);
        return route.abort();
      }
      const isApi = API.test(url.pathname);
      if (this.down === "all" || (this.down === "api" && isApi)) return route.abort("connectionrefused");
      if (!isApi) return route.continue();
      this.pending++;
      try {
        await this.answer(route, url);
      } finally {
        this.pending--;
      }
    });
  }

  private async answer(route: Route, url: URL): Promise<void> {
    const method = route.request().method();
    if (url.pathname === CHAT) return this.stream(route);
    const matched = matchRoute(method, url.pathname);
    const handler = matched && this.handlers.get(matched.key);
    if (!matched || handler === undefined || handler === null) {
      this.problems.push(`${method} ${url.pathname}：${matched ? "假后端没有准备这个接口的内容" : "规格里没有这个接口"}`);
      return route.fulfill({ status: 404, json: { error: "not found" } });
    }
    const body: unknown = route.request().postDataJSON() ?? undefined;
    this.calls.push({ key: matched.key, params: matched.params, query: Object.fromEntries(url.searchParams), body });
    this.note(`${matched.key} 的请求`, checkRequest(matched, url.searchParams, body));

    const refused = this.admit(matched);
    if (refused) {
      this.problems.push(`${matched.key}：这个人没有权限，页面不该去取`);
      return route.fulfill({ status: refused.status, json: refused.body });
    }

    const request = { params: matched.params, query: url.searchParams, body } as FakeRequest<RouteKey>;
    const reply = typeof handler === "function" ? await handler(request) : handler;
    if (reply instanceof Broken) return route.fulfill({ status: 500, json: { error: "internal error" } });
    if (reply instanceof OtherVersion) return route.fulfill({ status: successStatusOf(matched), json: reply.body });
    const [status, content] = reply instanceof Failure ? [reply.status, reply.body] : [successStatusOf(matched), this.trim(matched.key as RouteKey, reply)];
    this.note(`${matched.key} 的回应`, checkResponse(matched, status, content));
    this.sent += JSON.stringify(content) ?? "";
    return content === undefined ? route.fulfill({ status }) : route.fulfill({ status, json: content });
  }

  private stream(route: Route): Promise<void> {
    const cut = this.stopsWhileAnswering;
    if (cut) this.stop();
    const events = [
      { type: "text", round: 1, content: this.answerText },
      !cut && { type: "done", stats: { rounds: 1, totalToolCalls: 0, inputTokens: 1200, outputTokens: 40 }, end: "answered" },
    ];
    return route.fulfill({ contentType: "text/event-stream", body: events.filter(Boolean).map((e) => `data: ${JSON.stringify(e)}\n\n`).join("") });
  }

  private note(what: string, problems: string[]) {
    for (const p of problems.slice(0, 5)) this.problems.push(`${what}：${p}`);
  }
}
