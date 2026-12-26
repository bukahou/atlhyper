import { describe, expect, it } from "vitest";
import type { PodThrottling } from "@/api/pod-series";
import { podSeriesZh } from "@/i18n/locales/ui-podseries-zh";
import { throttlingLines } from "./throttling";

type Container = PodThrottling["containers"][number];
const measured = (name: string, level: Container["level"], pct: number, worstPct = pct): Container => ({ name, status: "measured", level, pct, worstPod: `${name}-pod`, worstPct, stoppedSeconds: 1 });
const without = (name: string, status: Container["status"]): Container => ({ name, status, level: null, pct: null, worstPod: null, worstPct: null, stoppedSeconds: null });
const lines = (t: PodThrottling | null, scope: "workload" | "pod" = "workload") => throttlingLines(t, scope, podSeriesZh);

describe("throttlingLines", () => {
  it("说得出是哪个容器、占多少、哪个 Pod 最多；没被限的容器不占一行", () => {
    const t: PodThrottling = { status: "measured", level: "high", containers: [measured("app", "high", 20, 35), measured("proxy", "some", 3), measured("idle", "none", 0), without("logger", "no_limit")] };
    expect(lines(t)).toEqual([
      { warn: true, text: "容器 app 经常被限流：20% 的时间段里用完了 CPU 上限、停下来等。最多的 Pod 是 app-pod，35%。" },
      { warn: false, text: "容器 proxy 偶尔被限流：3% 的时间段里用完了 CPU 上限、停下来等。最多的 Pod 是 proxy-pod，3%。" },
    ]);
    expect(lines(t, "pod")[0].text).toBe("容器 app 经常被限流：20% 的时间段里用完了 CPU 上限、停下来等。");
  });

  it("有数而都没被限：说没有；有的容器没采到另说一句，不一起算成没有", () => {
    expect(lines({ status: "measured", level: "none", containers: [measured("app", "none", 0.3)] })).toEqual([{ warn: false, text: "没有被限流。" }]);
    expect(lines({ status: "measured", level: "none", containers: [measured("app", "none", 0), without("proxy", "no_data")] }).map((l) => l.text)).toEqual([
      "没有被限流。", "容器 proxy 没有采到有没有被限流。",
    ]);
  });

  it("没有上限、没有采到、没查到分开说；旧版 Station 不带时一个字都不写", () => {
    expect(lines({ status: "no_limit", level: null, containers: [without("app", "no_limit")] })[0].text).toBe("没有设 CPU 上限，不会被限流。");
    expect(lines({ status: "no_data", level: null, containers: [without("app", "no_data")] })[0].text).toBe("没有采到有没有被限流。");
    expect(lines({ status: "failed", level: null, containers: [] })[0].text).toBe("有没有被限流这一次没查到。");
    expect(lines(null)).toEqual([]);
  });
});
