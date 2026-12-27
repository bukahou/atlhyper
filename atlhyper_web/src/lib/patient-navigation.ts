/**
 * 换页时主控正停着：等它回来再接着换。
 *
 * 网页与接口都由主控给。Next 换页时要取那一页的数据，取不到就改成让浏览器整页去开新地址——主控停着时开出来的是
 * 浏览器自己的错误页（或网关的一句 503），主控回来了它也不会好。这里让换页那一次取数一直等到取得到为止，
 * 页面留在原处，顶上照旧写着正在重连。
 */
const RETRY_MS = 3_000;

/** 主控停着时网关替它回的 */
const FROM_GATEWAY = new Set([502, 503, 504]);

/** Next 换页那一次取数（带 rsc 头）。提前取的也带，但优先级是 low：那种取不到就算了，用到时会再取 */
const isNavigation = (init?: RequestInit) => init?.priority !== "low" && new Headers(init?.headers).get("rsc") === "1";

export function patientNavigation(send: typeof fetch, onLost: () => void): typeof fetch {
  let latest = 0;
  return async (input, init) => {
    if (!isNavigation(init)) return send(input, init);
    const mine = ++latest;
    for (;;) {
      const response = await send(input, init).catch((error: unknown) => {
        if (error instanceof TypeError) return null; // 没有连上
        throw error;
      });
      if (response && !FROM_GATEWAY.has(response.status)) return response;
      onLost();
      await new Promise((resolve) => setTimeout(resolve, RETRY_MS));
      // 又点了别的页：Next 已经不要这一次的结果了
      if (mine !== latest) return new Promise<Response>(() => {});
    }
  };
}
