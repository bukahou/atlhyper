/** 环境体检：都接好了的集群（默认）、刚在一台 k3s 上装好的。内容照后端对这两种环境判出来的 */
import type { Handlers, Schemas } from "../support/routes";
import { CLUSTER } from "./session";
import { ago } from "./time";

const ALL_ON: Schemas["EnvironmentCheck"] = {
  clusterId: CLUSTER, checkedAt: ago(12), summary: { code: "environment.summary.attention", params: { attention: 1 } },
  tags: [
    { code: "environment.tag.version", params: { distribution: "k0s", version: "1.32" } },
    { code: "environment.tag.nodes", params: { count: 2 } },
    { code: "environment.tag.ingress", params: { kinds: ["Cilium"] } },
    { code: "environment.tag.no_mesh", params: {} },
    { code: "environment.tag.network", params: { kind: "Cilium" } },
    { code: "environment.tag.apps", params: { count: 2 } },
    { code: "environment.tag.argocd", params: {} },
  ],
  todo: [],
  attention: [
    { key: "sampled", about: { count: 1, services: ["checkout"] }, tag: { code: "environment.state.sampled", params: { percent: 10 } }, tone: "warn", why: { code: "environment.sampled.scaled", params: { count: 1, services: ["checkout"] } }, how: { kind: "link", code: "", link: "connect_apps", hosts: [] }, missing: null },
  ],
  fine: [
    { key: "k8s", text: { code: "environment.k8s.ok", params: { seconds: 12 } } },
    { key: "ingress_requests", text: { code: "environment.ingress.ok", params: { backends: 2, kinds: ["Cilium"] } } },
    { key: "logs", text: { code: "environment.logs.both", params: { count: 1, namespaces: ["database"] } } },
    { key: "traces", text: { code: "environment.traces.ok", params: { count: 2, known: 2 } } },
    { key: "node_metrics", text: { code: "environment.nodes.ok", params: { got: 2, total: 2 } } },
    { key: "container_usage", text: { code: "environment.usage.ok", params: { got: 1, total: 1 } } },
    { key: "volumes", text: { code: "environment.volumes.ok", params: { count: 1 } } },
    { key: "probes", text: { code: "environment.probes.ok", params: { count: 1 } } },
    { key: "packet_drops", text: { code: "environment.drops.ok", params: {} } },
    { key: "store", text: { code: "environment.store.ok", params: { days: 64, used: 419430400 } } },
    { key: "station", text: { code: "environment.station.ok", params: {} } },
  ],
  absent: [],
  unknown: [],
};

/** k3s 单机，入口是 nginx，应用什么都没接，有一个域名从里面打不开 */
export const FRESH_K3S: Schemas["EnvironmentCheck"] = {
  clusterId: CLUSTER, checkedAt: ago(12), summary: { code: "environment.summary.both", params: { attention: 2, todo: 3 } },
  tags: [
    { code: "environment.tag.version", params: { distribution: "k3s", version: "1.33" } },
    { code: "environment.tag.nodes", params: { count: 1 } },
    { code: "environment.tag.ingress", params: { kinds: ["ingress-nginx"] } },
    { code: "environment.tag.no_mesh", params: {} },
    { code: "environment.tag.network", params: { kind: "Flannel" } },
    { code: "environment.tag.no_apps", params: {} },
  ],
  todo: [
    { key: "ingress_requests", about: {}, tag: { code: "environment.state.missing", params: {} }, tone: "warn", why: { code: "environment.ingress.no_metrics", params: { kinds: ["ingress-nginx"] } }, how: { kind: "command", code: "helm upgrade ingress-nginx ingress-nginx --repo https://kubernetes.github.io/ingress-nginx --version 4.15.1 --namespace ingress-nginx --reuse-values --set controller.metrics.enabled=true", link: "ingress", hosts: [] }, missing: { code: "environment.ingress.missing", params: {} } },
    { key: "logs", about: {}, tag: { code: "environment.state.off", params: {} }, tone: "warn", why: { code: "environment.logs.off", params: {} }, how: { kind: "command", code: "helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values --set agent.containerLogs.namespaces='{shop}'", link: "container_logs", hosts: [] }, missing: { code: "environment.logs.missing", params: {} } },
    { key: "traces", about: {}, tag: { code: "environment.state.missing", params: {} }, tone: "warn", why: { code: "environment.traces.none", params: {} }, how: { kind: "env", code: "OTEL_EXPORTER_OTLP_ENDPOINT=http://atlhyper-otel-collector.atlhyper.svc:4317", link: "connect_apps", hosts: [] }, missing: { code: "environment.traces.missing", params: {} } },
  ],
  attention: [
    { key: "inside_blocked", about: { count: 1 }, tag: { code: "environment.state.look", params: {} }, tone: "warn", why: { code: "environment.inside.why", params: { count: 1 } }, how: { kind: "confirm_outside", code: "", link: "", hosts: ["shop.example.com"] }, missing: null },
    { key: "ingress_nginx_retired", about: {}, tag: { code: "environment.state.harmless", params: {} }, tone: "unknown", why: { code: "environment.retired.why", params: {} }, how: null, missing: null },
  ],
  fine: [
    { key: "k8s", text: { code: "environment.k8s.ok", params: { seconds: 12 } } },
    { key: "node_metrics", text: { code: "environment.nodes.ok", params: { got: 1, total: 1 } } },
    { key: "container_usage", text: { code: "environment.usage.ok", params: { got: 1, total: 1 } } },
    { key: "probes", text: { code: "environment.probes.ok", params: { count: 2 } } },
    { key: "store", text: { code: "environment.store.ok", params: { days: 64, used: 419430400 } } },
    { key: "station", text: { code: "environment.station.ok", params: {} } },
  ],
  absent: [
    { key: "volumes", text: { code: "environment.volumes.host_k3s", params: { count: 1 } } },
    { key: "packet_drops", text: { code: "environment.drops.other", params: { network: "Flannel" } } },
    { key: "etcd", text: { code: "environment.etcd.datastore", params: {} } },
    { key: "temperature", text: { code: "environment.temperature.why", params: {} } },
  ],
  unknown: [],
};

/** k3s 自带的 Traefik：装上就有数，耗时分得很粗，有一个后端认不出；另一种入口还采不到 */
export const TRAEFIK: Schemas["EnvironmentCheck"] = {
  ...FRESH_K3S, summary: { code: "environment.summary.attention", params: { attention: 4 } }, todo: [],
  attention: [
    { key: "ingress_requests", about: {}, tag: { code: "environment.state.missing", params: {} }, tone: "warn", why: { code: "environment.ingress.blocked", params: { kinds: ["ingress-nginx"] } }, how: { kind: "link", code: "", link: "ingress", hosts: [] }, missing: { code: "environment.ingress.missing", params: {} } },
    { key: "ingress_requests_other", about: {}, tag: { code: "environment.state.missing", params: {} }, tone: "warn", why: { code: "environment.ingress.no_metrics", params: { kinds: ["ingress-nginx"] } }, how: { kind: "argument", code: "--enable-metrics=true", link: "ingress", hosts: [] }, missing: { code: "environment.ingress.missing", params: {} } },
    { key: "ingress_backends", about: { count: 1 }, tag: { code: "environment.state.look", params: {} }, tone: "unknown", why: { code: "environment.ingress.backends", params: { count: 1, names: ["legacy@file"] } }, how: { kind: "link", code: "", link: "ingress", hosts: [] }, missing: null },
    { key: "ingress_coarse", about: {}, tag: { code: "environment.state.estimated", params: {} }, tone: "unknown", why: { code: "environment.ingress.coarse", params: {} }, how: { kind: "link", code: "", link: "ingress", hosts: [] }, missing: null },
  ],
};

export const environmentData = {
  "GET /api/v2/environment": ALL_ON,
  "GET /api/v2/environment/brief": { notice: null, reasons: {} },
  "GET /api/v2/environment/clusters": { clusters: [{ clusterId: CLUSTER, todo: 0, attention: 1, text: { code: "environment.row.attention", params: { attention: 1 } } }] },
} satisfies Handlers;
