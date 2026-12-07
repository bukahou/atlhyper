import { describe, it, expect } from "vitest";
import { uiZh } from "@/i18n/locales/ui-zh";
import { uiJa } from "@/i18n/locales/ui-ja";
import { parseAuthCallbackFragment } from "./auth-callback";

// 登录没完成时的那一句：按原因码取（⛔ 不比文案），cancelled 与 upstream 各有自己的一句
describe("登录没完成的说法", () => {
  it("cancelled、upstream 各自映射到自己的原因码与文案，不落到「没处理完」", () => {
    for (const ui of [uiZh, uiJa]) {
      const errors = ui.login.callback.errors as Record<string, string>;
      for (const code of ["cancelled", "upstream"]) {
        expect(parseAuthCallbackFragment(`#error=${code}`)).toEqual({ kind: "error", reason: code });
        expect(errors[code]).toBeTruthy();
        expect(errors[code]).not.toBe(errors.application);
      }
      expect(errors.cancelled).not.toBe(errors.upstream);
    }
  });

  it("cancelled 用中性的说法：登录页取消与登录方不允许这个账号是同一个原因码，不断定是用户自己取消的", () => {
    expect(uiZh.login.callback.errors.cancelled).toBe("登录没有完成：在登录页取消了，或这个账号没有被允许登录。");
    expect(uiJa.login.callback.errors.cancelled).toBe(
      "ログインは完了しませんでした：ログイン画面でキャンセルされたか、このアカウントのログインが許可されていません。",
    );
  });
});
