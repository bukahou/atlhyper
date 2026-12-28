import { describe, it, expect } from "vitest";
import { uiEn } from "@/i18n/locales/ui-en";
import { uiJa } from "@/i18n/locales/ui-ja";
import { uiZh } from "@/i18n/locales/ui-zh";
import { heldForApproval, parseAuthCallbackFragment } from "./auth-callback";

// 登录没完成时的那一句：按原因码取（⛔ 不比文案）；每种原因各有自己的一句，三种语言都有
describe("外部登录没完成的说法", () => {
  const codes = ["cancelled", "state", "upstream", "unavailable", "banned", "not_admitted", "internal", "applied", "awaiting_approval", "rejected", "too_many_applicants"];

  it("每个原因码各有各的说法", () => {
    for (const ui of [uiZh, uiJa, uiEn]) {
      const errors = ui.login.callback.errors as Record<string, string>;
      expect(Object.keys(errors).sort()).toEqual([...codes].sort());
      expect(new Set(Object.values(errors)).size).toBe(codes.length);
      for (const code of codes) {
        expect(parseAuthCallbackFragment(`#error=${code}`)).toMatchObject({ kind: "error", reason: code });
        expect(errors[code]).toBeTruthy();
      }
    }
  });

  it("cancelled 用中性的说法：在那边取消与那边不许这个账号是同一个原因码，不断定是用户自己取消的", () => {
    expect(uiZh.login.callback.errors.cancelled).toBe("登录没有完成：在登录页取消了，或这个账号没有被允许登录。");
    expect(uiJa.login.callback.errors.cancelled).toBe(
      "ログインは完了しませんでした：ログイン画面でキャンセルされたか、このアカウントのログインが許可されていません。",
    );
  });

  it("申请这几种不说成「没登录上」：标题另写；写明用的是哪个账号的也是这几种", () => {
    for (const ui of [uiZh, uiJa, uiEn]) {
      const { titles, failed } = ui.login.callback;
      expect(codes.filter((code) => titles[code as keyof typeof titles])).toEqual(codes.filter((code) => heldForApproval(code as Parameters<typeof heldForApproval>[0])));
      expect(new Set([failed, ...Object.values(titles)]).size).toBe(4);
    }
  });
});
