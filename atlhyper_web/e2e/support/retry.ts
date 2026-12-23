import type { Page } from "@playwright/test";

/** 失败的读请求一秒后再试一次；看失败的样子时不等这一秒 */
export const skipRetryWait = (page: Page) =>
  page.addInitScript(() => {
    const wait = window.setTimeout.bind(window);
    window.setTimeout = ((run: TimerHandler, ms?: number, ...args: unknown[]) => wait(run, ms === 1000 ? 0 : ms, ...args)) as typeof window.setTimeout;
  });
