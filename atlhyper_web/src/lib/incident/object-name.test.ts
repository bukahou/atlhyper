import { readdirSync, readFileSync, statSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import { zh } from "@/i18n/locales/zh";
import { ja } from "@/i18n/locales/ja";
import { en } from "@/i18n/locales/en";
import type { ChainLane, IncidentDetail } from "@/api/aiops";
import { laneNameText } from "./chain-linked";
import { factsOf } from "./facts";
import { rowText } from "./list-row";
import { objectName, subjectNameOf } from "./object-name";
import { rowName } from "./spread";

const logs = { incidentId: "inc-2", subject: "_cluster/logs/global", subjectType: "logs", subjectName: "global", subjectNamespace: "" };
const cart = { incidentId: "inc-3", subject: "shop/service/cart", subjectType: "service", subjectName: "cart", subjectNamespace: "shop" };

describe("整个集群的错误日志没有自己的名字：到处写成话", () => {
  it("三种语言都有，与类型的叫法是同一份", () => {
    for (const t of [zh, ja, en]) {
      expect(t.ui.incidents.subjectType.logs).toBe(t.ui.what.clusterLogs);
      expect(subjectNameOf(logs, t.ui.what)).toBe(t.ui.what.clusterLogs);
      expect(objectName("service", "global", t.ui.what)).toBe("global");
    }
  });
  it("列表的牵连、事件页标题下面、怎么传开的、故障链", () => {
    const texts = { copy: zh.ui.what, reasons: {} as never, signals: {} };
    const row = rowText({ ...cart, id: "inc-1", impacted: [logs, cart], blamed: null, what: null } as never, true, texts);
    expect(row.notes.join("")).toContain("牵连 全集群的错误日志、cart");
    const x = { startedAt: "2026-01-08T03:00:00Z", activeSeconds: 60, episodes: 1, state: "incident", impacted: [logs, cart], impacts: [] } as unknown as IncidentDetail;
    expect(factsOf(x, new Date("2026-01-08T03:05:00Z"), { names: zh.ui.what, copy: zh.ui.glance.facts, duration: zh.ui.incidents.duration, endUnknown: "" }).dragged).toBe("牵连 全集群的错误日志、cart");
    expect(rowName({ type: "logs", name: "global" }, zh.ui.incidents.subjectType)).toBe("全集群的错误日志");
    expect(laneNameText({ entity: { kind: "logs", name: "global", environment: "" } } as ChainLane, zh.aiops.grouping)).toBe("");
  });
});

// 守卫：页面里不直接写 subjectName（要经 subjectNameOf / whoOf / memberName）
const ROOT = path.resolve(__dirname, "../..");
const filesUnder = (dir: string): string[] => readdirSync(dir).flatMap((n) => (statSync(path.join(dir, n)).isDirectory() ? filesUnder(path.join(dir, n)) : [path.join(dir, n)]));
it("app/ 与 ui/ 里没有把主体名直接写进页面的", () => {
  const files = ["app", "ui"].flatMap((d) => filesUnder(path.join(ROOT, d))).filter((f) => f.endsWith(".tsx") && !f.includes(".test."));
  expect(files.length).toBeGreaterThan(300); // 目录走错时什么都查不到，也就什么都不报
  const raw = files.filter((f) => readFileSync(f, "utf8").split("\n").some((line) => /\.subjectName\b/.test(line)));
  expect(raw.map((f) => path.relative(ROOT, f))).toEqual([]);
});
