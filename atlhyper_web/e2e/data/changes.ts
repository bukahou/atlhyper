/** 变更：发布、伸缩、改配置 */
import type { Handlers, Schemas } from "../support/routes";
import { ago, HOUR, lastHour, MINUTE } from "./time";

type Day = Schemas["ChangeDay"];

type Change = Schemas["ChangeItem"];
type Row = Schemas["ChangeRow"];

export const image = (name: string, tag: string) => `registry.example.com/example-org/${name}:${tag}`;

const workload = (kind: string, namespace: string, name: string): Schemas["ChangeEntity"] => ({ key: `${namespace}/${kind}/${name}`, kind, namespace, name });

export const checkoutRelease: Change = {
  id: "chg-101",
  at: ago(52 * MINUTE),
  kind: "rollout",
  entity: workload("deployment", "shop", "checkout"),
  detail: { images: [{ container: "checkout", from: image("checkout", "3.5.5-1111111"), to: image("checkout", "3.5.6-abc1234") }], envChanged: true, envCount: { from: 12, to: 14 }, argoApp: "shop", argoRevision: "0000000000000000000000000000000000000001" },
  actor: "",
  version: { from: "3.5.5-1111111", to: "3.5.6-abc1234" },
  source: "k8s",
  origin: "argocd",
  after: { tone: "ok", services: 1, parts: [{ state: "fine", kind: "", count: 1, names: [], more: 0, minutes: 0, failed: 0 }] },
};

export const changes: Change[] = [
  checkoutRelease,
  { id: "chg-102", at: ago(20 * MINUTE), kind: "scale", entity: workload("deployment", "shop", "web"), detail: { replicas: { from: 2, to: 4 }, scaledBy: "hpa", hpa: "web" }, actor: "", source: "k8s", origin: "hpa" },
  { id: "chg-103", at: ago(31 * MINUTE), kind: "config_changed", entity: workload("deployment", "shop", "cart"), detail: { resourcesChanged: true, parts: ["probes", "containers"] }, actor: "", source: "k8s", origin: "manual" },
  { id: "chg-104", at: ago(38 * MINUTE), kind: "job_finished", entity: workload("cronjob", "batch", "nightly-report"), detail: { job: "nightly-report-29500000", result: "succeeded", durationSeconds: 95 }, actor: "", source: "k8s", origin: "schedule" },
  { id: "chg-105", at: ago(44 * MINUTE), kind: "command", entity: workload("deployment", "shop", "catalog"), detail: { action: "restart", status: "success", commandId: "cmd-501" }, actor: "admin", source: "atlhyper", origin: "atlhyper" },
  { id: "chg-106", at: ago(3 * HOUR), kind: "node_cordoned", entity: { key: "_cluster/node/node-3", kind: "node", namespace: "", name: "node-3" }, detail: {}, actor: "", source: "k8s", origin: "manual" },
  { id: "chg-107", at: ago(4 * HOUR), kind: "setting_changed", entity: { key: "", kind: "", namespace: "", name: "" }, detail: { setting: "slo_target", op: "update", host: "shop.example.com", fields: [{ key: "availability", from: "99.5", to: "99.9" }] }, actor: "admin", source: "atlhyper", origin: "atlhyper" },
];

export const single = (item: Change): Row => ({ id: item.id, at: item.at, items: [item], ...(item.after ? { after: item.after } : {}) });

/** 一次发布换了几个组件：后端合成一行 */
export const releaseRow = (minutesAgo: number, names: string[], from: string, to: string, after?: Row["after"]): Row => {
  const items = names.map((name, i): Change => {
    const detail = { images: [{ container: name, from: image(name, `dev-${from}`), to: image(name, `dev-${to}`) }], argoApp: "shop-dev", argoRevision: "0000002", argoAutomated: true };
    return { id: `rel-${to}-${name}`, at: ago((minutesAgo + i) * MINUTE), kind: "rollout", entity: workload("deployment", "shop-dev", `shop-${name}`), detail, version: { from, to }, actor: "", source: "k8s", origin: "argocd" };
  });
  return { id: items[0].id, at: items[0].at, items, release: { app: "shop-dev", version: { from, to }, container: "", components: [...names].sort() }, ...(after ? { after } : {}) };
};

type AfterPart = NonNullable<Row["after"]>["parts"][number];
/** 一次发布之后有没有变差：几个服务、哪一种情形 */
export const after = (services: number, state: AfterPart["state"], over: Partial<AfterPart> = {}): NonNullable<Row["after"]> => ({ tone: state === "still_worse" ? "warn" : state === "fine" ? "ok" : "unknown", services, parts: [{ state, kind: "", count: services, names: [], more: 0, minutes: 0, failed: 0, ...over }] });

/** 几次发布：刚发的还在看；一次带 12 个服务、两个变慢了；一次没有变差 */
export const releaseRows: Row[] = [
  releaseRow(6, ["web", "controller", "worker"], "2222222", "3333333", after(3, "watching", { minutes: 6 })),
  releaseRow(70, ["cart", "search", "payment"], "1111111", "2222222", after(12, "still_worse", { kind: "slower", count: 2, names: ["cart", "search"] })),
];

/** 平常事：作业跑成了、定时任务开始、HPA 自己伸缩 */
export const isRoutine = ({ items: [x] }: Row) => x.kind === "cronjob_started" || (x.kind === "job_finished" && x.detail.result === "succeeded") || (x.kind === "scale" && x.detail.scaledBy === "hpa");
/** 与假的「现在」同一个时区（测试进程与浏览器用同一个，见 playwright.config.ts） */
const localDate = (iso: string) => new Date(iso).toLocaleDateString("sv-SE");

/** 几行按天分段，像后端那样：之后变差了的在前，平常事另放 */
export function daysOf(rows: Row[]): Day[] {
  const dates = [...new Set(rows.map((r) => localDate(r.at)))].sort().reverse();
  return dates.map((date) => {
    const of = rows.filter((r) => localDate(r.at) === date);
    const seen = of.filter((r) => !isRoutine(r));
    const routine = of.filter(isRoutine);
    const kinds = [...new Set(routine.map((r) => r.items[0].kind))];
    return { date, rows: [...seen.filter((r) => r.after?.tone === "warn"), ...seen.filter((r) => r.after?.tone !== "warn")], routine, routineKinds: kinds.map((kind) => ({ kind, count: routine.filter((r) => r.items[0].kind === kind).length })) };
  });
}

const rows: Row[] = [...releaseRows, ...[...changes].sort((a, b) => b.at.localeCompare(a.at)).map(single)];

export const changesData = {
  "GET /api/v2/changes": {
    window: lastHour,
    filters: { kinds: ["rollout", "scale", "config_changed", "job_finished", "command", "node_cordoned", "setting_changed"], origins: ["atlhyper", "argocd", "hpa", "manual", "schedule"] },
    rows,
    days: daysOf(rows),
    total: rows.reduce((n, r) => n + r.items.length, 0),
    nextOffset: null,
  },
} satisfies Handlers;
