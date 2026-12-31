import { describe, expect, it } from "vitest";
import type { Machine } from "@/api/machines";
import { getTranslations } from "@/i18n";
import { noLogsFrom } from "./log-origin";

const t = getTranslations("zh");
const machine = (over: object) => ({ outdated: false, lacks: { why: "", collect: [], measures: [] }, reads: [], docker: "ok", collect: { logs: "warning", docker: true, files: ["/var/log/a.log"], apps: false, programs: true }, ...over }) as unknown as Machine;
const web = { source: "container", origin: "shop-web" } as const;

describe("只看一个来源、一条都没有时，分得开是哪一种", () => {
  it("收着的，这段时间它没有输出；装之前的不补", () => {
    const { text, canAdd } = noLogsFrom(machine({}), web, t);
    expect(text).toContain("收着的，这段时间它没有输出");
    expect(text).toContain("装之前的");
    expect(canAdd).toBe(false);
  });
  it("没有选收 Docker：给按钮去加", () => {
    const got = noLogsFrom(machine({ docker: "off", collect: { logs: "all", docker: false, files: [], apps: false, programs: true } }), web, t);
    expect(got).toEqual({ text: "这台机器没有选要看 Docker，容器的日志没有收。", canAdd: true });
  });
  it("读不了、看不到 Docker 的各说各的", () => {
    expect(noLogsFrom(machine({ reads: [{ what: "container_logs", path: "", state: "driver" }] }), web, t).text).toContain("不把日志写成文件");
    expect(noLogsFrom(machine({ docker: "gone" }), web, t).text).toContain("好几分钟没有收到 Docker 的数据");
    expect(noLogsFrom(machine({ reads: [{ what: "logs", path: "", state: "denied" }] }), web, t).text).toContain("收着的");
  });
  it("系统日志只收警告以上的，说出来：正常跑完的脚本不会有", () => {
    const unit = { source: "journal", origin: "backup.service" } as const;
    expect(noLogsFrom(machine({}), unit, t).text).toContain("只收警告以上");
    expect(noLogsFrom(machine({ collect: { logs: "off", docker: true, files: [], apps: false, programs: true } }), unit, t).canAdd).toBe(true);
  });

  it("Mac 收不了系统日志：不叫人去改收什么", () => {
    const none = noLogsFrom(machine({ lacks: { why: "mac", collect: ["logs", "docker"], measures: [] } }), { source: "journal", origin: "" }, t);
    expect(none).toEqual({ text: "Mac 上收不了：系统日志", canAdd: false });
  });
});
