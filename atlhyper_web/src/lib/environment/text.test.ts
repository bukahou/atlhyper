import { describe, expect, it } from "vitest";
import { getTranslations } from "@/i18n";
import type { EnvironmentCode } from "@/types/environment";
import { environmentName, environmentText } from "./text";

const now = new Date("2026-12-01T00:00:00Z");
const zh = getTranslations("zh").ui;
const en = getTranslations("en").ui;
const text = (code: string, params: Record<string, unknown> = {}, ui = zh) => environmentText({ code: code as EnvironmentCode, params }, ui, now);

describe("环境体检的一句话", () => {
  it("认不出是哪一种 K8s 时写 K8s", () => {
    expect(text("environment.tag.version", { distribution: "k3s", version: "1.33" })).toBe("k3s 1.33");
    expect(text("environment.tag.version", { distribution: "", version: "1.32" })).toBe("K8s 1.32");
  });
  it("字节、多久以前、时刻写成人看的", () => {
    expect(text("environment.store.ok", { used: 419430400, days: 60 })).toBe("用了 400 MiB，照现在的速度够 60 天");
    expect(text("environment.k8s.ok", { seconds: 12 })).toBe("12 秒前");
    expect(text("environment.telemetry.down", { at: "2026-11-30T20:00:00Z" })).toMatch(/^从 .*\d+:\d+ 起没有新的监控数据。$/);
  });
  it("几个名字用本语言的标点连起来，没列全的写一共几个", () => {
    expect(text("environment.tag.ingress", { kinds: ["Traefik", "ingress-nginx"] })).toBe("入口：Traefik、ingress-nginx");
    expect(environmentName("sampled", { services: ["a", "b"], count: 7 }, zh, now)).toBe("a、b 等 7 个的请求数是推算的");
    expect(environmentName("sampled", { services: ["a"], count: 1 }, en, now)).toBe("Request counts of a are estimates");
    expect(environmentName("inside_blocked", { count: 1 }, en, now)).toBe("1 domain can’t be opened from inside");
  });
  it("后端比页面新、不认识的代码给空串", () => expect(text("environment.new.thing")).toBe(""));
});
