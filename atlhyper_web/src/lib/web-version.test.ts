import { describe, expect, it } from "vitest";
import { newVersionStep } from "./web-version";

const base = { own: "v1", served: "v2", reloadedFor: null, unsaved: false };

describe("网页换了新版之后怎么办", () => {
  it("自动刷新一次；为同一版刷新过的只提示，之后又换了一版的可以再刷新一次", () => {
    expect(newVersionStep(base)).toBe("reload");
    expect(newVersionStep({ ...base, reloadedFor: "v2" })).toBe("notice");
    expect(newVersionStep({ ...base, served: "v3", reloadedFor: "v2" })).toBe("reload");
  });
  it("有没保存的内容时只提示", () => {
    expect(newVersionStep({ ...base, unsaved: true })).toBe("notice");
  });
  it("网页还是这一版、或问不到时什么都不做", () => {
    expect(newVersionStep({ ...base, served: "v1" })).toBe("none");
    expect(newVersionStep({ ...base, served: null })).toBe("none");
  });
});
