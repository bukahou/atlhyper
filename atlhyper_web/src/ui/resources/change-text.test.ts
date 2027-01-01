import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import type { ChangeItem } from "@/api/changes";
import { resourcesJa } from "@/i18n/locales/ui-resources-ja";
import { resourcesZh } from "@/i18n/locales/ui-resources-zh";
import { changeLine, changeText, durationText, singleRow } from "./change-text";

// 默认不带来源（只看「改了什么」那几行）；来源那一行在各自的用例里给
const base = { id: "1", at: "2026-11-28T07:02:00Z", entity: { key: "shop/deployment/checkout", kind: "deployment", namespace: "shop", name: "checkout" }, actor: "", source: "k8s", origin: "" as ChangeItem["origin"] } as const;
const item = (kind: ChangeItem["kind"], detail: ChangeItem["detail"], extra: Partial<ChangeItem> = {}): ChangeItem => ({ ...base, kind, detail, ...extra });

describe("changeText", () => {
  it("发布：逐个列出换了镜像的容器，再列资源与环境变量的变化", () => {
    const r = changeText(item("rollout", { images: [{ container: "app", from: "app:v1", to: "app:v2" }], resourcesChanged: true, envCount: { from: 3, to: 4 } }), resourcesZh);
    expect(r.title).toBe("发布");
    expect(r.sub).toEqual(["app 的镜像从 app:v1 换成 app:v2", "改了资源申请或上限", "环境变量从 3 个变成 4 个"]);
  });

  it("改到 sidecar 的发布写明是哪几个（先后、去重由后端做）", () => {
    const r = changeText(item("rollout", { images: [{ container: "store", from: "store:v1", to: "store:v2" }], sidecars: ["store"] }), resourcesZh);
    expect(r.sub).toEqual(["store 的镜像从 store:v1 换成 store:v2", "改到了 sidecar：store"]);
    expect(changeText(item("rollout", { resourcesChanged: true, sidecars: ["proxy", "store"] }), resourcesZh).sub).toEqual(["改了资源申请或上限", "改到了 sidecar：proxy、store"]);
  });

  it("镜像没变的发布也有说明：滚动重启、环境变量的值改了；什么都没认出来（含更早的记录）写明镜像没变", () => {
    expect(changeText(item("rollout", { restarted: true }), resourcesZh).sub).toEqual(["滚动重启"]);
    expect(changeText(item("rollout", { envChanged: true }), resourcesZh).sub).toEqual(["改了环境变量（个数没变）"]);
    for (const text of [resourcesZh, resourcesJa]) {
      const r = changeText(item("rollout", {}), text);
      expect(r.sub).toHaveLength(1);
      expect(r.sub[0]).toBe(text.change.otherSettings);
    }
    // 有操作人时说明仍在（操作人写进来源那一行）
    expect(changeText(item("rollout", {}, { actor: "ops-a", origin: "argocd" }), resourcesZh).sub).toEqual([resourcesZh.change.otherSettings, "来源：Argo CD 同步（ops-a 操作）"]);
  });

  it("调副本：前后的数写进标题", () => {
    expect(changeText(item("scale", { replicas: { from: 2, to: 3 } }), resourcesZh).title).toBe("副本数从 2 调到 3");
    // 是谁调的：HPA / 手动（归 HPA 管时提醒会被改回）/ 说不准（那一轮没采到 HPA）照旧
    expect(changeText(item("scale", { replicas: { from: 2, to: 3 }, scaledBy: "hpa", hpa: "checkout" }, { origin: "hpa" }), resourcesZh)).toEqual({ title: "HPA 自动把副本数从 2 调到 3", sub: ["来源：HPA 自动伸缩"] });
    expect(changeText(item("scale", { replicas: { from: 2, to: 1 }, scaledBy: "manual", hpa: "checkout", client: "kubectl-scale" }, { origin: "manual" }), resourcesZh)).toEqual({ title: "副本数从 2 调到 1", sub: ["归 HPA checkout 管，会被改回", "来源：手动（kubectl-scale）"] });
    // 同一次经 AtlHyper 调的只有一行：写清是谁经 AtlHyper 调的
    expect(changeText(item("scale", { replicas: { from: 2, to: 1 }, scaledBy: "manual", commandId: "c" }, { origin: "atlhyper", actor: "ops-a" }), resourcesZh)).toEqual({ title: "副本数从 2 调到 1", sub: ["来源：AtlHyper 下发（ops-a 操作）"] });
    expect(changeText(item("scale", { replicas: { from: 2, to: 3 }, scaledBy: "unknown" }), resourcesZh).title).toBe("副本数从 2 调到 3");
  });

  it("来源：Argo 同步带应用与提交、发布写出改了哪一类、认不出时给出改过它的客户端", () => {
    expect(changeText(item("rollout", { resourcesChanged: true, argoApp: "shop", argoAutomated: true, argoRevision: "abc1234" }, { origin: "argocd" }), resourcesZh).sub).toEqual(["改了资源申请或上限", "来源：Argo CD 自动同步 shop（提交 abc1234）"]);
    expect(changeText(item("rollout", { parts: ["probes", "volumes"], clients: ["helm"] }, { origin: "unknown" }), resourcesZh).sub).toEqual(["改了健康检查（探针）", "改了卷或挂载", "来源：认不出是谁改的（改过它的客户端：helm）"]);
    expect(changeText(item("rollout", { restarted: true, client: "kubectl-rollout" }, { origin: "restart" }), resourcesJa).sub).toEqual(["ローリング再起動", "変更元：ローリング再起動（kubectl-rollout）"]);
  });

  it("设置的修改：哪一类、怎么改的；有审计权限时有条件的名字与前后的值", () => {
    const probe = item("setting_changed", { setting: "probe", op: "update", host: "shop.example.com" }, { origin: "atlhyper", source: "atlhyper" });
    expect(changeText(probe, resourcesZh)).toEqual({ title: "修改了外部探测的配置", sub: [] });
    expect(changeText(probe, resourcesJa).title).toBe("外形監視の設定を変更");
    const cond = item("setting_changed", { setting: "alert_condition", op: "disable", conditionName: "支付慢", fields: [{ key: "enabled", from: "true", to: "false" }, { key: "x", from: null, to: "1" }] }, { origin: "atlhyper", actor: "alice", source: "atlhyper" });
    expect(changeText(cond, resourcesZh)).toEqual({ title: "停用了告警条件", sub: ["条件：支付慢", "enabled：true → false", "x：1（更早的值没有记录）", "alice 操作"] });
  });

  it("Job 结束：结果与用时", () => {
    expect(changeText(item("job_finished", { result: "failed", durationSeconds: 300 }), resourcesZh).sub).toEqual(["失败 · 5 分钟"]);
  });

  it("用时：与给模型写变更的那一份同一张表，两边写出来的字一样", () => {
    const table = path.resolve(__dirname, "../../../../atlhyper_master/changes/record/testdata/durations.json");
    const spans = JSON.parse(readFileSync(table, "utf8")) as { seconds: number; text: string }[];
    expect(spans.length).toBeGreaterThan(10);
    for (const { seconds, text } of spans) expect(durationText(seconds, resourcesZh), `${seconds} 秒`).toBe(text);
  });

  it("作业的开始与结束不写「谁改的」：认不出谁起的不写来源，定时任务、手动建的照写", () => {
    expect(changeText(item("job_finished", { result: "succeeded" }, { origin: "none" }), resourcesZh).sub).toEqual(["成功 · —"]);
    expect(changeText(item("job_finished", { result: "succeeded", client: "kubectl-create" }, { origin: "manual" }), resourcesZh).sub).toEqual(["成功 · —", "来源：手动（kubectl-create）"]);
    expect(changeText(item("cronjob_started", { job: "backup-1" }, { origin: "schedule" }), resourcesZh).sub).toEqual(["来源：定时任务"]);
  });

  it("节点重启：换了内核写前后，没换写当前版本；来源认不出照写；日文同义", () => {
    const node = { entity: { key: "_cluster/node/n1", kind: "node", namespace: "", name: "n1" } };
    const r = changeText(item("node_rebooted", { kernel: { from: "7.0.0-43-generic", to: "7.0.0-44-generic" } }, { ...node, origin: "unknown" }), resourcesZh);
    expect(r.title).toBe("节点重启");
    expect(r.sub[0]).toBe("内核 7.0.0-43-generic → 7.0.0-44-generic");
    expect(r.sub).toHaveLength(2);
    expect(changeText(item("node_rebooted", { kernelVersion: "6.8.0-1" }, node), resourcesZh).sub).toEqual(["内核没变（6.8.0-1）"]);
    expect(changeText(item("node_rebooted", {}, node), resourcesZh)).toEqual({ title: "节点重启", sub: [] });
    const ja = changeText(item("node_rebooted", { kernel: { from: "a", to: "b" } }, node), resourcesJa);
    expect(ja).toEqual({ title: "ノード再起動", sub: ["カーネル a → b"] });
  });
  it("网卡断开：几次、隔多久、连回来没有", () => {
    const text = (detail: ChangeItem["detail"]) => changeText(item("node_nic_down", detail, { origin: "none" }), resourcesZh);
    expect(text({ nic: "eno1", times: 1 })).toEqual({ title: "节点的网卡断开过", sub: ["eno1 断了 1 次"] });
    expect(text({ nic: "eno1", times: 3, spanSeconds: 600 }).sub).toEqual(["eno1 在 10 分钟里断了 3 次"]);
    expect(text({ nic: "eno1", times: 1, spanSeconds: 300, loose: true, down: true }).sub).toEqual(["eno1 断了 1 次：之后 5 分钟采不到它，断开的时刻在这一段里", "记下时还没连回来"]);
    expect(changeText(item("node_nic_down", { nic: "eno1", times: 2 }), resourcesJa).sub.join()).not.toMatch(/[{}]/);
  });

  it("Pod 镜像就地改动：改了带模板写的；换回来不再写模板；只知道与模板不一致时写现在是什么；日文同义", () => {
    const pod = { entity: { key: "shop/pod/checkout-1", kind: "pod", namespace: "shop", name: "checkout-1" } };
    const changed = { container: "app", from: "registry.example.com/shop/checkout:1.4", to: "registry.example.com/pause:3.10", template: "registry.example.com/shop/checkout:1.4", restored: false };
    expect(changeText(item("pod_image_changed", changed, pod), resourcesZh)).toEqual({
      title: "Pod 的镜像被就地改动",
      sub: ["app 的镜像从 registry.example.com/shop/checkout:1.4 换成 registry.example.com/pause:3.10", "模板写的是 registry.example.com/shop/checkout:1.4"],
    });
    const back = { ...changed, from: changed.to, to: changed.from, restored: true };
    expect(changeText(item("pod_image_changed", back, pod), resourcesZh)).toEqual({
      title: "Pod 的镜像被就地换回了模板写的",
      sub: ["app 的镜像从 registry.example.com/pause:3.10 换成 registry.example.com/shop/checkout:1.4"],
    });
    const mismatch = { ...changed, from: "" };
    expect(changeText(item("pod_image_changed", mismatch, pod), resourcesZh)).toEqual({
      title: "Pod 的镜像与模板不一致",
      sub: ["app 现在是 registry.example.com/pause:3.10", "模板写的是 registry.example.com/shop/checkout:1.4"],
    });
    expect(changeText(item("pod_image_changed", mismatch, pod), resourcesJa).title).toBe("Pod のイメージがテンプレートと一致しません");
  });

  it("AtlHyper 的指令：动作、状态与操作人", () => {
    const r = changeText(item("command", { action: "restart", status: "success" }, { actor: "ops-a", source: "atlhyper" }), resourcesZh);
    expect(r.title).toBe("AtlHyper 下发的操作：滚动重启");
    expect(r.sub).toEqual(["成功", "ops-a 操作"]);
    // 不认识的动作照原样显示
    expect(changeText(item("command", { action: "new_action" }, { source: "atlhyper" }), resourcesZh).title).toBe("AtlHyper 下发的操作：new_action");
  });

  it("方案的执行与改回：改动类型写成话", () => {
    expect(changeText(item("plan_executed", { planId: "plan-1", change: "scale" }, { actor: "alice", source: "atlhyper" }), resourcesZh)).toEqual({ title: "方案执行：调副本数", sub: ["alice 操作"] });
    expect(changeText(item("plan_rolled_back", { planId: "plan-1", change: "set_resources" }, { source: "atlhyper" }), resourcesZh).title).toBe("方案没达标，已改回：改 CPU / 内存");
  });

  it("方案的每种改动类型都有中日文（回到上一次的镜像不显示内部名）", () => {
    expect(changeText(item("plan_executed", { planId: "plan-1", change: "rollback_image" }, { source: "atlhyper" }), resourcesZh).title).toBe("方案执行：回到上一次的镜像");
    expect(changeText(item("plan_executed", { planId: "plan-1", change: "rollback_image" }, { source: "atlhyper" }), resourcesJa).title).not.toContain("rollback_image");
    for (const kind of ["scale", "update_image", "restart", "set_resources", "rollback_image"]) {
      for (const text of [resourcesZh, resourcesJa]) {
        expect(changeText(item("plan_executed", { planId: "plan-1", change: kind }, { source: "atlhyper" }), text).title).not.toContain(kind);
      }
    }
  });

  it("没有补充信息的种类只有标题", () => {
    expect(changeText(item("config_changed", { kind: "configmap" }), resourcesZh)).toEqual({ title: "内容改了", sub: [] });
  });
});

describe("changeLine：列表里的一行", () => {
  const images = [{ container: "app", from: "registry.example.com/app:dev-1111111", to: "registry.example.com/app:dev-2222222" }];
  const release = item("rollout", { images, envChanged: true, argoApp: "shop" }, { origin: "argocd", version: { from: "1111111", to: "2222222" } });

  it("换了镜像：先写换到哪一版，完整的镜像地址不在这一行", () => {
    expect(changeLine(singleRow(release), resourcesZh)).toEqual({ entity: "shop/checkout", title: "发布 1111111 → 2222222", notes: "还改了 1 处设置", origin: "Argo CD 同步" });
  });

  it("说不出换到哪一版（只换了镜像仓库）时照写镜像", () => {
    expect(changeLine(singleRow({ ...release, version: undefined }), resourcesZh).notes).toContain("registry.example.com/app:dev-2222222");
  });

  it("主容器没换、只换了一个 sidecar：照样只写从哪版到哪版，写明是哪个容器，不写完整的镜像地址", () => {
    const station = item("rollout", { images, sidecars: ["app"], argoApp: "shop" }, { origin: "argocd", sidecarVersion: { container: "app", from: "1111111", to: "2222222" } });
    expect(changeLine(singleRow(station), resourcesZh)).toEqual({ entity: "shop/checkout", title: "发布 1111111 → 2222222", notes: "换的是 app", origin: "Argo CD 同步" });
    expect(changeLine(singleRow({ ...station, detail: { ...station.detail, envChanged: true } }), resourcesZh).notes).toBe("换的是 app · 还改了 1 处设置");
    expect(changeText(station, resourcesZh).sub.join()).toContain("registry.example.com/app:dev-2222222");
  });

  it("几个 sidecar 各换各的：写是哪几个，地址点开看", () => {
    const two = item("rollout", { images: [...images, { container: "proxy", from: "registry.example.com/proxy:v1", to: "registry.example.com/proxy:v2" }], sidecars: ["app", "proxy"] });
    expect(changeLine(singleRow(two), resourcesZh).notes).toBe("改到了 sidecar：app、proxy");
  });

  it("一起换的只是同一个 sidecar：写明是它的版本", () => {
    const row = { ...singleRow(release), items: [release, release], release: { app: "shop-dev", version: { from: "v1", to: "v2" }, container: "proxy", components: ["api", "web"] } };
    expect(changeLine(row, resourcesZh).notes).toBe("api、web · 换的是 proxy");
  });

  it("几个组件合成一行：写应用与组件；从不同的版本换过来时只写换到哪一版", () => {
    const row = { ...singleRow(release), items: [release, release], release: { app: "shop-dev", version: { from: "", to: "2222222" }, container: "", components: ["api", "web"] } };
    expect(changeLine(row, resourcesZh)).toEqual({ entity: "shop-dev", title: "发布 2222222", notes: "api、web", origin: "Argo CD 同步" });
  });

  it("来源说不出时不写；AtlHyper 下发的写操作人", () => {
    expect(changeLine(singleRow(item("job_finished", { result: "succeeded" }, { origin: "none" })), resourcesZh).origin).toBe("");
    expect(changeLine(singleRow(item("command", { action: "restart", status: "success" }, { origin: "atlhyper", actor: "ops-a" })), resourcesZh).origin).toBe("ops-a 操作");
  });
});

describe("durationText", () => {
  it("与事件页同一种写法：不到一分钟写秒，之后按分、时分、天时；没有值显示占位", () => {
    const zh = (sec: number | null) => durationText(sec, resourcesZh);
    expect([45, 90, 600, 5400, 7200, 9600, 93600].map(zh)).toEqual(["45 秒", "2 分钟", "10 分钟", "1 小时 30 分钟", "2 小时", "2 小时 40 分钟", "1 天 2 小时"]);
    expect(zh(null)).toBe("—");
  });
});
