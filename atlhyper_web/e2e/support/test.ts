/**
 * 用例的公共部分：假后端、固定的时间、登录身份、主题与语言；结束时核对控制台没有报错、收发都符合规格。
 */
import { expect, test as base } from "@playwright/test";
import type { Language } from "@/types/common";
import { getTranslations } from "@/i18n";
import { defaultData } from "../data";
import { admin, me } from "../data/session";
import { NOW } from "../data/time";
import { FakeBackend } from "./backend";
import { Failure } from "./routes";

export type Viewer = "admin" | "guest";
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
  settled: () => Promise<void>;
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
    if (viewer === "guest") signOut(backend);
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
      { user: viewer === "admin" ? admin : null, theme, language },
    );
    await provide(page);
  },

  app: async ({ page, backend }, provide) => {
    const settled = async (showsLoading = false) => {
      do await page.evaluate(untilSteady, showsLoading);
      while (backend.pending > 0);
    };
    await provide({
      settled: () => settled(),
      open: async (path, { showsLoading } = {}) => {
        await page.goto(path);
        await settled(showsLoading);
      },
    });
  },
});

/** 没登录时后端怎么回 */
function signOut(backend: FakeBackend) {
  backend.on("GET /api/v2/auth/me", me(null));
  backend.on("POST /api/v2/auth/session/refresh", () => new Failure(401, { error: "session expired", code: "session_expired" }));
}

/** 页面画好了：没有还在取的块，字体就位，连着一小段时间没有再变 */
function untilSteady(showsLoading: boolean): Promise<void> {
  const QUIET_MS = 80;
  const loading = () => (!showsLoading && document.querySelector("[aria-busy=true], .skel") !== null) || document.body.innerText.trim() === "";
  return document.fonts.ready.then(
    () =>
      new Promise((done) => {
        let timer = 0;
        const restart = () => {
          clearTimeout(timer);
          timer = window.setTimeout(() => {
            if (loading()) return;
            watcher.disconnect();
            done();
          }, QUIET_MS);
        };
        const watcher = new MutationObserver(restart);
        watcher.observe(document.documentElement, { subtree: true, childList: true, attributes: true, characterData: true });
        restart();
      }),
  );
}

export { expect };
