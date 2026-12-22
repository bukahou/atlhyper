/** 变更：发布、伸缩、改配置 */
import type { Handlers, Schemas } from "../support/routes";
import { ago, HOUR, lastHour, MINUTE } from "./time";

type Change = Schemas["ChangeItem"];

export const image = (name: string, tag: string) => `registry.example.com/example-org/${name}:${tag}`;

const workload = (kind: string, namespace: string, name: string): Schemas["ChangeEntity"] => ({ key: `${namespace}/${kind}/${name}`, kind, namespace, name });

export const checkoutRelease: Change = {
  id: "chg-101",
  at: ago(52 * MINUTE),
  kind: "rollout",
  entity: workload("deployment", "shop", "checkout"),
  detail: { images: [{ container: "checkout", from: image("checkout", "3.5.5-1111111"), to: image("checkout", "3.5.6-abc1234") }], envChanged: true, envCount: { from: 12, to: 14 }, argoApp: "shop", argoRevision: "0000000000000000000000000000000000000001" },
  actor: "",
  source: "k8s",
  origin: "argocd",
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

export const changesData = {
  "GET /api/v2/changes": {
    window: lastHour,
    filters: { kinds: ["rollout", "scale", "config_changed", "job_finished", "command", "node_cordoned", "setting_changed"], origins: ["atlhyper", "argocd", "hpa", "manual", "schedule"] },
    items: changes,
    total: changes.length,
    nextOffset: null,
  },
} satisfies Handlers;
