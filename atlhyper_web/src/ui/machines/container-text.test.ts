import { describe, expect, it } from "vitest";
import type { Machine, MachineContainer } from "@/api/machines";
import { getTranslations } from "@/i18n";
import { containersAside, containerState, containersSummary } from "./container-text";

const now = new Date("2026-12-29T06:00:00Z");
const container = (over: Partial<MachineContainer>): MachineContainer => ({
  name: "web", image: "shop/web:2", project: "", state: "running", quiet: false, uptimeSeconds: 9 * 86400, stoppedAt: null, cpuPct: 1, memoryBytes: 1, restarts: 0, alerting: false, whyQuiet: "", ...over,
});

describe("容器写成几句", () => {
  const t = getTranslations("zh");
  it.each<[string, Partial<MachineContainer>, string, string]>([
    ["在跑", {}, "ok", "在跑 · 9 天"],
    ["停了，算出了事", { state: "stopped", stoppedAt: "2026-12-29T05:49:00Z", alerting: true }, "warn", "11 分钟前停了"],
    ["停了，不算出了事", { state: "stopped", stoppedAt: "2026-12-29T05:49:00Z", whyQuiet: "together" }, "", "11 分钟前停了"],
    ["说不出来", { state: "unknown" }, "", "现在说不出"],
  ])("%s", (_name, over, tone, text) => expect(containerState(container(over), now, t)).toEqual({ tone, text }));

  it.each<[string, Partial<Machine>, ReturnType<typeof containersSummary>]>([
    ["几个在跑；停着却不算出了事的不提", { docker: "ok", containers: { running: 8, stopped: 2, alerting: 0 } }, { tone: "", text: "8 个在跑" }],
    ["停了的", { docker: "ok", containers: { running: 8, stopped: 2, alerting: 1 } }, { tone: "warn", text: "1 个停了" }],
    ["一个在跑的都没有", { docker: "ok", containers: { running: 0, stopped: 0, alerting: 0 } }, { tone: "", text: "没有在跑的" }],
    ["没有 Docker", { docker: "missing", containers: null }, { tone: "", text: "没有 Docker" }],
    ["Docker 停了：不拿停之前的数说", { docker: "gone", containers: { running: 8, stopped: 0, alerting: 0 } }, { tone: "warn", text: "看不到 Docker" }],
    ["还没有看到过", { docker: "waiting", containers: null }, null],
    ["机器没有声音的说不出", { state: "silent", docker: "ok", containers: { running: 8, stopped: 0, alerting: 0 } }, null],
  ])("列表：%s", (_name, over, want) => expect(containersSummary({ state: "ok", ...over } as Machine, t)).toEqual(want));

  it("表旁边：在跑的几个，停着的几个", () => {
    expect(containersAside({ containers: { running: 2, stopped: 1, alerting: 0 } } as Machine, t)).toBe("2 个在跑 · 1 个停了");
    expect(containersAside({ containers: null } as Machine, t)).toBe("");
  });
});
