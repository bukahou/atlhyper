import { describe, expect, it } from "vitest";
import type { Machine } from "@/api/machines";
import { getTranslations } from "@/i18n";
import { fill } from "@/lib/format/template";
import { addsFiles, collectText, DEFAULT_COLLECT, filesOf, unreadTexts } from "./collect-text";

const NONE = { why: "", collect: [], measures: [] } as Machine["lacks"];
const MAC = { why: "mac", collect: ["scripts", "logs", "docker", "apps"], measures: ["memPressure"] } as Machine["lacks"];

describe("收什么", () => {
  const t = getTranslations("zh");
  it("写成一句：指标与脚本一直在，不收的不写", () => {
    expect(collectText({ collect: DEFAULT_COLLECT, lacks: NONE }, t)).toBe("指标、脚本、每个程序用了多少、系统日志（警告以上）、Docker 容器");
    expect(collectText({ collect: { logs: "off", docker: false, files: [], apps: false, programs: false }, lacks: NONE }, t)).toBe("指标、脚本");
    expect(collectText({ collect: { logs: "all", docker: false, files: ["/a/b", "/a/c"], apps: false, programs: true }, lacks: NONE }, t)).toBe("指标、脚本、每个程序用了多少、系统日志（全部）、2 条日志文件");
  });
  it("读不了的各写一句，读得了的不写；改过还没再跑一次命令的不说旧的", () => {
    const m = { lacks: NONE, outdated: false, reads: [{ what: "logs", path: "", state: "ok" }, { what: "container_logs", path: "", state: "driver" }, { what: "file", path: "/srv/a.log", state: "denied" }] } as unknown as Machine;
    const said = unreadTexts(m, t);
    expect(said).toHaveLength(2);
    expect(said[1]).toContain("/srv/a.log：没有权限读");
    expect(unreadTexts({ ...m, outdated: true }, t)).toEqual([]);
  });
  it("装的时候没有点名的文件：要再跑一次命令时也说是哪几个，不说成没有权限", () => {
    const m = { lacks: NONE, outdated: true, switching: false, reads: [{ what: "file", path: "/srv/a.log", state: "denied" }, { what: "file", path: "/srv/new.log", state: "not_allowed" }] } as unknown as Machine;
    for (const lang of ["zh", "ja", "en"] as const) {
      const said = unreadTexts(m, getTranslations(lang));
      expect(said).toHaveLength(1);
      expect(said[0]).toContain("/srv/new.log");
      expect(said[0]).not.toBe(fill(getTranslations(lang).ui.machines.collect.unread.file.denied, { path: "/srv/new.log" }));
    }
    expect(unreadTexts({ ...m, switching: true }, t)).toEqual([]);
  });
  it("只有新加的要再跑一次命令，去掉的、换了先后的不用", () => {
    expect(addsFiles(["/a/b", "/a/c"], ["/a/c", "/a/b"])).toBe(false);
    expect(addsFiles(["/a/b", "/a/c"], ["/a/c"])).toBe(false);
    expect(addsFiles(["/a/b"], ["/a/b", "/a/*"])).toBe(true);
  });
  it("输入框里的空行、空白不算", () => expect(filesOf(" /a/b \n\n/a/c\n")).toEqual(["/a/b", "/a/c"]));

  it("Mac：收不了的不写成在收、也不当成读不了，没有权限的文件说去哪里准许", () => {
    const m = { lacks: MAC, outdated: false, switching: false, collect: { ...DEFAULT_COLLECT, files: ["/Users/a/Documents/x.log"] }, reads: [{ what: "logs", path: "", state: "unsupported" }, { what: "file", path: "/Users/a/Documents/x.log", state: "denied" }] } as unknown as Machine;
    expect(collectText(m, t)).toBe("指标、每个程序用了多少、1 条日志文件");
    const said = unreadTexts(m, t);
    expect(said).toHaveLength(1);
    expect(said[0]).toContain("完全磁盘访问权限");
    expect(unreadTexts({ ...m, lacks: NONE }, t)[0]).not.toContain("完全磁盘访问权限");
  });
});
