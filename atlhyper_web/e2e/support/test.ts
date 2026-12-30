/**
 * 用例的公共部分：假后端、固定的时间、登录身份、主题与语言；结束时核对控制台没有报错、收发都符合规格。
 */
import { expect, test as base } from "@playwright/test";
import type { Language } from "@/types/common";
import { getTranslations } from "@/i18n";
import { defaultData } from "../data";
import { NOW } from "../data/time";
import { FakeBackend } from "./backend";
import { ACCOUNTS, signInAs, type Viewer } from "./viewer";

export type Theme = "dark" | "light";

interface Options {
  viewer: Viewer;
  theme: Theme;
  language: Language;
}

interface App {
  /** 打开一页，等到画好；页面里本来就陈列着加载中的样子时给 showsLoading */
  open: (path: string, options?: { showsLoading?: boolean }) => Promise<void>;
  /** 点了、改了窗口大小之后，等到重新画好 */
  settled: (options?: { showsLoading?: boolean }) => Promise<void>;
}

interface Fixtures {
  backend: FakeBackend;
  /** 控制台里的报错；用例里本来就该有的（如故意断开后端）自己清掉 */
  consoleErrors: string[];
  app: App;
  /** 当前语言的界面文字：断言用它，⛔ 不另抄一份 */
  t: ReturnType<typeof getTranslations>;
}

export const test = base.extend<Fixtures & Options>({
  viewer: ["admin", { option: true }],
  theme: ["dark", { option: true }],
  language: ["zh", { option: true }],

  t: async ({ language }, provide) => provide(getTranslations(language)),

  backend: async ({ context, baseURL, viewer }, provide) => {
    const backend = new FakeBackend(defaultData);
    signInAs(backend, viewer);
    await backend.attach(context, new URL(baseURL!).origin);
    await provide(backend);
    expect(backend.problems, "页面与假后端的收发都符合规格").toEqual([]);
  },

  consoleErrors: async ({}, provide) => {
    const errors: string[] = [];
    await provide(errors);
    expect(errors, "控制台没有报错").toEqual([]);
  },

  page: async ({ page, backend: _backend, consoleErrors, viewer, theme, language }, provide) => {
    page.on("console", (m) => m.type() === "error" && consoleErrors.push(`${m.text()} ${m.location().url}`));
    page.on("pageerror", (e) => consoleErrors.push(String(e)));
    await page.clock.setFixedTime(NOW);
    await page.addInitScript(
      ({ user, theme, language }) => {
        // 只在第一次打开时写：页面自己改过的（如切换主题、退出登录）刷新后要留着
        if (localStorage.getItem("atlhyper-language")) return;
        localStorage.setItem("atlhyper-language", language);
        localStorage.setItem("atlhyper-ui-theme", theme);
        if (user) localStorage.setItem("user", JSON.stringify(user));
      },
      { user: ACCOUNTS[viewer], theme, language },
    );
    await provide(page);
  },

  app: async ({ page, backend }, provide) => {
    const settled = async (showsLoading = false) => {
      do await page.evaluate(untilSteady, showsLoading);
      while (backend.pending > 0);
    };
    await provide({
      settled: ({ showsLoading } = {}) => settled(showsLoading),
      open: async (path, { showsLoading } = {}) => {
        await page.goto(path);
        await settled(showsLoading);
      },
    });
  },
});

/** 页面画好了：没有还在取的块，字体就位，图按现在的宽度画过，滑进来、变清楚这种会结束的动画做完了，连着一小段时间没有再变 */
function untilSteady(showsLoading: boolean): Promise<void> {
  const QUIET_MS = 80;
  // 图按像素画（SVG 的 width 就是量到的宽度）：字体后到、内容变长冒出滚动条，框变窄了而图还没重画时不能量；动画做到一半，字还是半透明的，也不能量。最多等这么久
  const FIT_MS = 3000;
  const started = performance.now();
  const chartsFit = () =>
    [...document.querySelectorAll(".chart > svg[width]")].every((svg) => Math.abs(Number(svg.getAttribute("width")) - svg.parentElement!.clientWidth) <= 1);
  // 一直转的（骨架、实时的那个点）没有尽头，不等
  const moving = () => document.getAnimations().some((a) => a.playState === "running" && a.effect?.getComputedTiming().endTime !== Infinity);
  const drawn = () => document.fonts.status === "loaded" && ((chartsFit() && !moving()) || performance.now() - started > FIT_MS);
  const loading = () => (!showsLoading && document.querySelector("[aria-busy=true], .skel") !== null) || document.body.innerText.trim() === "";
  return document.fonts.ready.then(
    () =>
      new Promise((done) => {
        let timer = 0;
        const restart = () => {
          clearTimeout(timer);
          const mine = window.setTimeout(() => {
            if (loading()) return;
            // 图量到新宽度要等浏览器真的画过一帧（ResizeObserver），机器忙时一帧可能比 QUIET_MS 还久：再等两帧，中间没有变才算
            requestAnimationFrame(() =>
              requestAnimationFrame(() =>
                setTimeout(() => {
                  if (timer !== mine) return;
                  if (!drawn()) return restart();
                  watcher.disconnect();
                  done();
                }),
              ),
            );
          }, QUIET_MS);
          timer = mine;
        };
        const watcher = new MutationObserver(restart);
        watcher.observe(document.documentElement, { subtree: true, childList: true, attributes: true, characterData: true });
        restart();
      }),
  );
}

export { expect };
