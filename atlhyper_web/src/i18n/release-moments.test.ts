import { describe, expect, it } from "vitest";
import { ja } from "./locales/ja";
import { zh } from "./locales/zh";

/**
 * 一次发布有两个时刻，页面上各写各的：发布记录的时刻 = 工作负载的模板开始变更（「最近的代码改动」）；
 * 版本历史的时刻 = 第一次看到新版本的 Pod 在跑（新旧判断、修改历史）。两处差一两分钟，都只写「发布」会像同一件事对不上。
 */
describe("发布的两个时刻", () => {
  for (const [lang, t, started, running] of [
    ["zh", zh, "开始发布", "开始运行"],
    ["ja", ja, "リリース開始", "稼働開始"],
  ] as const) {
    it(`${lang}：发布记录写开始发布，版本历史写开始运行`, () => {
      const { origin, history } = t.ui.codeLocate;
      expect(t.ui.code.release).toContain(`{time} ${started}`);
      for (const text of [origin.liveSince, origin.release, origin.notCompared, history.live.history]) {
        expect(text).toContain(running);
        expect(text).not.toContain(started);
      }
    });
  }
});
