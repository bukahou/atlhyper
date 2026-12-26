import { describe, expect, it } from "vitest";
import { uiZh } from "@/i18n/locales/ui-zh";
import { demoBannerParts, SECTION_PERMISSION } from "./demo-banner";

const s = uiZh.states;

describe("设置页的演示数据横幅", () => {
  it("没登录：说要哪一级、登录后由管理员开通，给「登录」", () => {
    const b = demoBannerParts({ title: "要「管理员」权限才能看", need: "", hint: s.lockedLogin, loggedIn: false }, s);
    expect(b.showLogin).toBe(true);
    expect(b.text).toContain("「管理员」");
    expect(b.text).toContain(s.lockedLogin);
  });

  it("已登录但等级不够：不叫人去登录，请管理员开通", () => {
    const b = demoBannerParts({ title: "要「管理员」权限才能看", need: "", hint: s.lockedAskAdmin, loggedIn: true }, s);
    expect(b.showLogin).toBe(false);
    expect(b.text).toContain(s.lockedAskAdmin);
    expect(b.text).not.toContain("登录");
  });

  it("每个设置分区都有自己要的权限", () => {
    expect(SECTION_PERMISSION).toMatchObject({ notify: "notify.manage", members: "user.manage", clusters: "clusters.manage", audit: "audit.read" });
  });
});
