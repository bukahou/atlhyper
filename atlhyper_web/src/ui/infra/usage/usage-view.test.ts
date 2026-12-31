import { describe, expect, it } from "vitest";
import { whoUsesZh } from "@/i18n/locales/ui-who-uses-zh";
import { amount, lastIsNow, programsSpan, ranking, rowName, spotAt, stackLayers, type UsageList, type UsageRow } from "./usage-view";

const row = (kind: UsageRow["kind"], name: string, points: number[], over: Partial<UsageRow> = {}): UsageRow => ({ kind, name, inside: "", color: 1, value: 0, peak: 0, share: 0, points, ...over });
const list: UsageList = {
  resource: "cpu", stepSeconds: 30, times: ["2030-01-01T00:00:00Z", "2030-01-01T00:00:30Z"], total: [40, 21],
  rows: [row("timer", "backup.py", [30, 0], { inside: "cron", value: 15 }), row("service", "shop", [5, 21], { value: 13 }), row("other", "", [5, 0], { value: 2.5, color: 0 })],
  order: [[0, 1, 2], [1]],
};
const at = (text: string) => Date.parse(`2030-01-01T${text}Z`);

describe("谁在用", () => {
  it("指着哪一刻就是哪一格；隔得远的是没有数，不拿最近的顶上", () => {
    expect([spotAt(list, at("00:00:00")), spotAt(list, at("00:00:20")), spotAt(list, at("00:01:20")), spotAt(list, at("00:05:00"))]).toEqual([0, 1, 1, "none"]);
    expect(spotAt({ ...list, times: [] }, at("00:00:00"))).toBe("none");
  });

  it("排行照后端给的先后，「其他」另放；那一格没有用的不写成 0", () => {
    const names = (spot: Parameters<typeof ranking>[1]) => ranking(list, spot).lines.map((x) => `${x.row.name} ${x.value}`);
    expect([names(0), names(1), names("whole"), names("none")]).toEqual([["backup.py 30", "shop 5"], ["shop 21"], ["backup.py 15", "shop 13"], []]);
    expect([ranking(list, 0).other?.value, ranking(list, 1).other]).toEqual([5, null]);
  });

  it("收到的最后一格离末尾远时不叫现在", () => {
    expect([lastIsNow(list, "2030-01-01T00:02:00Z"), lastIsNow(list, "2030-01-01T00:20:00Z"), lastIsNow({ ...list, times: [] }, "2030-01-01T00:02:00Z")]).toEqual([true, false, false]);
  });

  it("名字：在哪个服务里跑的、是什么；没有名字的几种由这边写", () => {
    const say = (r: UsageRow) => Object.values(rowName(r, whoUsesZh)).filter(Boolean).join(" · ");
    expect([...list.rows, row("pods", "", []), row("session", "", []), row("container", "shop-web", [])].map(say)).toEqual(["backup.py · 在 cron 里", "shop · 服务", "其他", "所有的 Pod", "登录后跑的其他程序", "shop-web · 容器"]);
  });

  it("各样怎么写；看哪一段；叠加图一行一层、颜色照后端给的", () => {
    expect([amount("cpu", 4.21), amount("cpu", 61.7), amount("memory", 412 * 1024 ** 2), amount("write", 64 * 1024 ** 2)]).toEqual(["4.2%", "62%", "412 MiB", "64 MiB/s"]);
    expect([programsSpan({ kind: "preset", preset: "24h" }, 24), programsSpan({ kind: "custom", from: "a", to: "b" }, 3)]).toEqual([{ hours: 24 }, { start: "a", end: "b" }]);
    expect(stackLayers(list).map((l) => [l.className, l.points.map((p) => p.v)])).toEqual([["hue1", [30, 0]], ["hue1", [5, 21]], ["hue0", [5, 0]]]);
  });
});
