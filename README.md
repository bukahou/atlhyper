# AtlHyper

**Next-Generation Kubernetes SRE Platform for the AI Era**

English | [中文](docs/static/readme/README_zh.md) | [日本語](docs/static/readme/README_ja.md)

---

AtlHyper is an SRE platform for Kubernetes. It watches one or more clusters, turns metrics, traces, logs, SLOs, changes and Kubernetes state into incidents with a fault chain, and can investigate them with an AI model and propose changes that a person approves.

It is built for a common problem: these signals usually live in separate tools, and connecting them during an outage is left to the person on call. AtlHyper maps every signal onto the same entities (ingress, service, Pod, node), keeps a dependency graph between them, and works out which problem started first and what it affected.

It has three parts:

- **Master** — Holds the state, decides what is a problem, and serves the API and the web UI. There is one.
- **Station** — One per cluster. It receives and stores the traces, logs and metrics of the cluster, reads Kubernetes, and runs commands. It connects to the Master, so the cluster needs no open inbound port.
- **Agent** — One per node. It sends what only that node knows to the Station: CPU, memory, disks, network, how much each Pod uses and, if you turn it on, the logs of its containers. It also takes the traces, logs and metrics of the applications on its node and passes them on.

The variables that configure the Station are still named `AGENT_*`.

---

## Features

### Incidents

- **Overview brief** — A rule-based summary at the top of the home page (status, a headline, a few sentences, suggested questions) with request volume, error rate, P95 latency and risk score.
- **Incidents and fault chain** — Incidents are opened by the AIOps engine, by built-in detectors or by alert conditions you define. Each incident shows a fault chain: every affected member on a shared time axis, when it started and how long after the source, with the evidence for each link.
- **Grouping** — Incidents caused by the same failure are related: downstream incidents are attached to the source incident along the dependency graph, and incidents that start together (same detector, a node going down, replicas of one workload) are grouped so they are investigated once and notified once. A problem that comes back shortly after recovery counts as the same incident.
- **Claim and hand off** — Take an incident, hand it to someone else with a note, or release it. Every step goes into the incident timeline.
- **Postmortems** — After recovery, a postmortem with detection, notification, response and recovery times, impact, root cause and follow-ups. The AI model can write the first draft; a person edits and confirms it, or marks it as not needed.

### AI investigation and changes

- **Investigation** — The AI model reads the incident through read-only tools (cluster state, metrics, traces, logs, changes and, when connected, code on GitHub) and gives a root cause, what it confirmed, what it ruled out, what is still uncertain and the steps it took.
- **Ask** — A chat page for questions about the cluster, using the same tools, with streamed answers.
- **Change plans** — When an investigation suggests a concrete change (restart, scale, roll back to the previous image, update image, set resources, capture a profile), AtlHyper can turn it into a plan. A person approves it, AtlHyper sends the command, watches the result for a while, and reverts the change if it did not help and can be undone. Objects whose replicas an HPA manages, or that an auto-syncing Argo CD application owns, are not changed directly.
- **Autonomy levels** — An administrator chooses how far AtlHyper may go. See [Automation and AI](#automation-and-ai).

### Signals

- **Services and dependency map** — Services ranked by impact; a four-layer map (entry, gateways and front ends, business services, data); per-service detail with endpoints, runtime metrics (threads or goroutines, memory, GC pauses, connection pools), Kubernetes events, configuration and release markers with before/after comparison.
- **Traces** — Trace list filtered by service and duration, waterfall view, span attributes and the logs of the same request.
- **Logs** — Search and filters, counts over time by level, structured log entries linked to traces.
- **Errors** — Errors grouped by service, error type and operation, marked as new, returning, increasing or ongoing, with where they happen, what the failing requests have in common, samples and recent code changes.
- **Changes** — One timeline of rollouts, scaling, configuration changes, Jobs, node cordon and reboot, in-place image changes, commands and plans run by AtlHyper, and settings changes. Each change shows who made it (AtlHyper, Argo CD, HPA, a rollout restart, kubectl, a schedule) when that can be determined.
- **SLO and external probes** — SLO targets, error budgets and latency distribution per public domain, from ingress metrics. The Station also probes each public domain and records whether it can be reached and when its certificate expires.
- **Infrastructure and capacity** — Node hardware metrics and health, the 21 Kubernetes resource types, forecasts of when volumes, node memory and schedulable memory run out, and workloads whose requests differ from actual use (a fix can be turned into a plan).
- **AI apps** — Services in the cluster that call LLMs (including AtlHyper itself), from traces that follow the OpenTelemetry GenAI conventions: calls, token use, errors and, if the service records them, prompts and responses.
- **On-demand profiling** — Capture CPU, heap or goroutine profiles from Pods that expose a container port named `pprof`.
- **Collection status** — The top bar shows how fresh each signal is (metrics, traces, logs, SLO, Kubernetes) and whether collectors are online.

### Operations and administration

- **Multi-cluster** — Register clusters and issue a token for the Station of each.
- **Cluster operations** — Restart Pods and workloads, scale, update an image, cordon and uncordon nodes. A dialog shows the relevant facts before anything is sent.
- **Notifications** — Email (SMTP) and Slack (webhook). Routing rules, silences, inhibition, grouping, repeat reminders, retries and a list of what was sent. Built-in detectors can be switched off one by one.
- **Permissions and sign-in** — Four permission levels; one list of members decides who gets in, with a password they set themselves or through an OpenID Connect provider; service accounts with tokens for the MCP endpoint.
- **Audit log** — Who did what, when, and how it turned out.
- **MCP server** — An optional endpoint that lets Claude and other AI clients use AtlHyper's read-only tools. People connect them by signing in to AtlHyper and allowing them; no separate authorization server is needed.
- **GitHub** — Connect a GitHub App so that the AI can read code and commits, and releases show the commits they brought in.
- **Languages** — The web UI is available in Chinese, Japanese and English.

---

## Automation and AI

All AI features need a model. They stay off until an administrator adds a model provider in **Settings → AI** and assigns it to a role. Providers: OpenAI, OpenAI-compatible services (vLLM, LM Studio, gateways), Anthropic, Google Gemini, Ollama and AWS Bedrock. Models are configurable; AtlHyper does not depend on a specific one.

| Role | Used for |
|------|----------|
| Incident summary (`background`) | Short incident summaries |
| Investigation (questions) (`chat`) | The Ask page |
| Deep analysis (`analysis`) | Incident investigations and postmortem drafts |

Each role has its own provider, daily and monthly token and call limits, and an optional model to use when the limit is reached.

How far AtlHyper may go is set by one of four levels:

| Level | What happens | Default |
|-------|--------------|---------|
| 0 Watch | No automatic investigation; investigations are started by hand | |
| 1 Investigate | Incidents at or above a chosen severity are investigated automatically; no plans are created | Yes, once a model is assigned to Deep analysis |
| 2 Propose | Changes suggested by an investigation become plans that wait for approval | Off; an administrator turns it on |
| 3 Act | Plans that match an allowlist run without waiting for approval; others wait as in level 2 | Off; an administrator turns it on |

The level 3 allowlist can only contain restarts, scaling, rolling back to the previous image and capturing a profile, each limited to chosen object kinds and namespaces. Updating an image and changing resources always need a person to approve. So do, even when allowlisted, changes in `kube-*` namespaces or AtlHyper's own namespace, scaling to 0, and changes to objects that AtlHyper's own records do not connect to the incident it investigated.

---

## Tech Stack

| Component | Technology | Description |
|-----------|------------|-------------|
| **Master** | Go 1.26 + net/http + SQLite (or your own MySQL / TiDB) | Serves the web UI and the API; state, AIOps engine, AI, plans, notifications, MCP endpoint |
| **Station** | Go 1.26 + client-go; OpenTelemetry Collector; ClickHouse | Cluster snapshots, commands and external probes; receives, stores and queries traces, logs and metrics |
| **Agent** | One program, with the libraries of node_exporter and the OpenTelemetry Collector in it | Metrics of one node and its Pods and, if turned on, container logs; passes on the telemetry of the applications on the node |
| **Web** | Next.js 16 + React 19 + TanStack Query + Zustand | Web UI, exported to static files that are built into the Master; charts and the dependency map are drawn in SVG |
| **AI** | OpenAI (and compatible) / Anthropic / Gemini / Ollama / AWS Bedrock | Investigation, chat, summaries and postmortem drafts |

---

## Architecture

```
  Browser ──── web UI, /api/v2 ──────────┐        External AI clients ── MCP ──┐
                                         ▼                                      ▼
┌─────────────────────────────────────────────────────────────────────────────────────┐
│ Master                                                                              │
│                                                                                     │
│   Gateway (web UI, API, sign-in, permissions)     MCP endpoint (read-only tools)    │
│        │                                                                            │
│   Service (queries and operations)                                                  │
│        │                                                                            │
│   DataHub (latest snapshots, in memory) · SQLite · Command queue                    │
│                                                                                     │
│   AIOps engine · AI (models, tools) · Plans · Notifications · Errors · Changes      │
│   SLO · Capacity · Probes · Postmortems · Profiles · ...                            │
│                                                                                     │
│   Station endpoint (snapshots, commands, heartbeats)                                │
└────────────────────────────────────────▲────────────────────────────────────────────┘
                                         │  HTTP, one token per cluster
               ┌─────────────────────────┼─────────────────────────┐
               │                         │                         │
┌──────────────┴──────────────┐ ┌────────┴────────────┐ ┌──────────┴──────────┐
│ Station (cluster A)         │ │ Station (cluster B) │ │ Station (cluster N) │
│                             │ │                     │ │                     │
│ Station program:            │ │         ...         │ │         ...         │
│   Kubernetes API, commands, │ │                     │ │                     │
│   external probes, queries  │ │                     │ │                     │
│      ▼                      │ │                     │ │                     │
│ ClickHouse ◀── Collector    │ │                     │ │                     │
└────────────────────▲────────┘ └─────────────────────┘ └─────────────────────┘
                     │ OTLP
             ┌───────┴───────┐
             │ Agent         │
             │ (every node)  │ also: CPU, disks, Pods, logs
             └───────▲───────┘
                     │ OTLP, on the same node
         ┌───────────┴────────────┐
         │ Applications           │
         │ (OpenTelemetry SDK)    │
         │ traces, logs, metrics  │
         └────────────────────────┘
```

---

## Screenshots

### Overview
The brief at the top, request volume, error rate, P95 latency and risk score, and the services, public domains, nodes, logs, incidents and changes that need attention.

![Overview](docs/static/img/01-overview.png)

### Incidents
Ongoing and recovered incidents, incidents per day for the last 7 days, and objects that keep having problems.

![Incidents](docs/static/img/02-incidents.png)

### Incident Detail
Impact scope, the fault chain on one time axis (the source, its dependencies and the incidents grouped under it), and the evidence behind each step.

![Incident Detail](docs/static/img/03-incident-detail.png)

### Changes
Rollouts, scaling, configuration changes, Jobs and node events in one timeline, with who made each change.

![Changes](docs/static/img/04-changes.png)

### Services
Services ranked by impact, with request volume, error rate and latency.

![Services](docs/static/img/05-services.png)

### Dependency Map
Four layers (entry, gateways and front ends, business services, data); the panel on the right shows the selected service.

![Dependency Map](docs/static/img/06-service-map.png)

### Service Detail
Status, endpoints, runtime metrics, Kubernetes events and release markers of one service.

![Service Detail](docs/static/img/06-service-detail.png)

### Errors
Errors grouped by service, type and operation, marked as new, returning, increasing or ongoing.

![Errors](docs/static/img/07-errors.png)

### AI Apps
Services that call LLMs: calls, token use and errors by use.

![AI Apps](docs/static/img/08-ai-apps.png)

### Infrastructure
Node CPU, memory, disk and Pods, and hardware health.

![Infrastructure](docs/static/img/09-infra.png)

### Capacity
When volumes and memory will run out, and workloads whose requests differ from actual use.

![Capacity](docs/static/img/09-infra-capacity.png)

### Logs
Log counts over time by level and by service. Log entries are shown to users with Viewer access, those [collected from containers](#collect-the-logs-of-containers) only with Operator access; guests see the counts.

![Logs](docs/static/img/10-logs.png)

### Traces
Request count, error rate, P95 and the slowest span of a service. Trace lists and details are shown to users with Viewer access.

![Traces](docs/static/img/11-traces.png)

---

## Data Flow

### Station ↔ Master

```
[Snapshots]   Station ──▶ Master
              Kubernetes resources and events, plus per-window aggregates queried from
              ClickHouse (services, calls between services, ingress SLO, node metrics, logs)

[Commands]    Master queue ◀── Station polls ──▶ runs the command ──▶ result ──▶ Master
              Writes: restart, scale, update image, set resources, cordon / uncordon
              Reads:  trace, log, metric and probe queries; Pod logs; ConfigMap and Secret
                      values; profile capture

[Heartbeat]   Station ──▶ Master (connection state)
```

Data that only exists in ClickHouse (single traces, log entries, long time ranges) is fetched on demand through the command channel, so the Master never connects to ClickHouse itself.

### Telemetry pipeline

```
[Traces, logs, metrics]  Applications ──▶ Agent ────▶ Collector ──▶ ClickHouse
[Node metrics]           Agent on the node ──────────▶ Collector ──▶ ClickHouse
[Machines outside]       Agent ──▶ Master ─────────▶ Collector ──▶ ClickHouse
[Container logs]         log files ──▶ Agent ───────▶ Collector ──▶ ClickHouse
[Pod metrics]            kubelet ────────▶ Agent ───▶ Collector ──▶ ClickHouse
[Ingress metrics]        ingress or gateway ────────▶ Collector ──▶ ClickHouse
[Probe results]          Station's probes (OTLP) ───▶ Collector ──▶ ClickHouse
                                                      └─── in the Station ───┘
```

The Station reads the standard tables of the Collector's ClickHouse exporter. Ingress metrics are queried under neutral names (`ingress_request_total`, `ingress_request_duration_bucket`), so the Collector maps the metrics of the ingress or gateway onto those names; the Helm chart does this for the community ingress-nginx, Traefik and the Cilium Gateway API. Calls between services come from traces, so no service mesh is required. Container logs are collected only for the namespaces you name.

---

## Deployment

### Install on Kubernetes (Helm)

One command installs the Master, a Station and an Agent on every node into one namespace, registers the cluster and connects it.

You need:

- Kubernetes 1.29 or later with Linux nodes (amd64 or arm64), and Helm 3.14 or later. See [Supported environments](#supported-environments).
- A default StorageClass (or `persistence.storageClass`) and 21 GiB of volumes.
- Permission to create ClusterRoles.
- metrics-server is recommended: it provides the CPU and memory use of nodes and Pods.
- If your cluster enforces Pod Security Standards: a namespace with the level `privileged`. The Agents use the network and the file system of their node.

The OpenTelemetry Operator and cert-manager are not needed.

```bash
git clone https://github.com/bukahou/atlhyper.git && cd atlhyper

helm install atlhyper ./deploy/helm/atlhyper \
  --namespace atlhyper --create-namespace \
  --set clusterId=my-cluster
```

**v4 has not been released yet**, so the images this command asks for do not exist. Until then take the `dev` branch and name the images yourself, the newest `dev-…` tag of [controller](https://github.com/bukahou/atlhyper/pkgs/container/atlhyper-controller) and of [station](https://github.com/bukahou/atlhyper/pkgs/container/atlhyper-station). The two tags usually differ: an image is built only when its part changed.

```bash
git clone --branch dev https://github.com/bukahou/atlhyper.git && cd atlhyper

helm install atlhyper ./deploy/helm/atlhyper \
  --namespace atlhyper --create-namespace \
  --set clusterId=my-cluster \
  --set master.imageTag=<controller-tag> --set station.imageTag=<station-tag>
```

`clusterId` is the name of this cluster in AtlHyper. The images come from GitHub Container Registry (ghcr.io) and are those of the released version the chart names (`appVersion` in `Chart.yaml`). To use another build, set `image.tag` to a published tag of the [controller](https://github.com/bukahou/atlhyper/pkgs/container/atlhyper-controller) and [station](https://github.com/bukahou/atlhyper/pkgs/container/atlhyper-station) images; when their tags differ, set `master.imageTag` and `station.imageTag`.

Open the web UI and sign in as `admin` with the generated password:

```bash
kubectl -n atlhyper get secret atlhyper-secrets -o jsonpath='{.data.MASTER_ADMIN_PASSWORD}' | base64 -d; echo
kubectl -n atlhyper port-forward svc/atlhyper-controller 8080:8080    # then open http://localhost:8080
```

Then open **Environment check** (linked at the top of the overview while something is missing, and always found through ⌘K): it lists what was recognized in your cluster, which data arrives, and how to turn on what does not.

By default the web UI and the API are reachable only inside the cluster: no Ingress, NodePort or LoadBalancer is created. To publish the web UI, use `ingress.*` or `gateway.*` (Gateway API) and serve it over HTTPS: browsers keep the sign-in only over HTTPS or on localhost.

#### Send data from your applications

Applications send traces, logs and metrics (OTLP) to `http://atlhyper-otel-collector.atlhyper.svc:4317` (gRPC) or `:4318` (HTTP). Traces of health checks are not kept: `/actuator/health`, `/healthz`, `/livez`, `/readyz`, `/health` and `/-/healthy`, `/-/ready`.

- **The Agent on the node of the application takes the data** and passes it on to the Station. While the Station restarts, it keeps in memory what it has taken; when it is full it refuses more, and the SDK sends again later. The Station still knows which Pod sent what, so there is nothing to set in the applications.
- **A network policy that limits what applications can reach** must allow TCP ports 19317 (gRPC) and 19318 (HTTP) on the addresses of the nodes, with Cilium the entity `host`: the Agent uses the network of its node.
- **When the Agents cannot be used, applications send straight to the Station.** This is needed when applications run on nodes without an Agent (Windows, virtual nodes), and when the Agents do not recognise the network of the cluster. An Agent lets in only its own node and the Pods on it. It recognises them with flannel (k3s) and Cilium, where this is tested, and with Calico and the networks of EKS, GKE, AKS and kind, which connect Pods in the same way. It does not with OVN-Kubernetes (OpenShift), Antrea, Weave, and Pods attached with macvlan or ipvlan: there it refuses the applications too, and its log says so. The address stays the same:

  ```bash
  helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values \
    --set agent.applications.route=station
  ```
- **If applications send only a share of their traces**, requests per second and request counts are scaled back up as long as the traces say what the share is (the `ot=th:` entry of `tracestate`, which the Collector's `probabilistic_sampler` writes). The samplers the SDKs use by default do not write it. If the application also sends the metric `http.server.request.duration`, AtlHyper compares the two and marks the service; the counts then cover only what arrived. Error rate and latency are right in both cases.
- **If they send through a Collector of your own**, add its `k8sattributes` processor. Without the names of the Pods in the data, AtlHyper cannot tell where a service runs.

#### What is installed

| Pod | What it does | Containers | Volume |
|-----|--------------|------------|--------|
| `atlhyper-controller-…` | The Master, with the web UI and the API | `controller` | `atlhyper-controller-data` 1 GiB |
| `atlhyper-station-0` | The Station: receives telemetry (`collector`), stores it (`clickhouse`), reads Kubernetes and runs commands (`station`) | `clickhouse`, `collector`, `station` | `atlhyper-station-data` 20 GiB |
| `atlhyper-agent-…` | The Agent, one Pod per node | `agent` | - |

The chart always installs a Master together with one Station. It cannot yet install a Station alone that reports to a Master in another cluster.

#### Supported environments

| | Environments | What to know |
|---|---|---|
| **Supported** | Kubernetes you run yourself and k3s, 1.29 or later; Linux nodes on amd64 and arm64; applications that send OpenTelemetry, and applications that send nothing; Linux machines outside the cluster, see [Machines outside the cluster](#machines-outside-the-cluster) | A problem here is a bug, please report it. Requests, error rate and latency of the ingress come from the community ingress-nginx, Traefik and the Cilium Gateway API, see [Requests at the ingress](#requests-at-the-ingress) |
| **Works, with gaps** | EKS, GKE and AKS with ordinary nodes; Envoy Gateway, Istio, Linkerd; OpenShift; applications that only have Prometheus metrics; Macs with Apple silicon outside the cluster | The control plane of a managed cluster cannot be seen. Other gateways and service meshes: external probes only. OpenShift must allow the Agents (host network, file system of the node), needs `agent.applications.route=station`, and its Routes are not read. Prometheus metrics of applications are not collected |
| **Not supported** | Windows nodes; GKE Autopilot and EKS Fargate; clusters with IPv6 only; request figures of F5's NGINX Ingress Controller; ingress that is not HTTP | Windows nodes in a mixed cluster are left alone, the rest works; applications on them can send telemetry with `agent.applications.route=station`. Autopilot and Fargate do not allow the Agents. The telemetry ports listen on IPv4 |

So far AtlHyper has run for longer only on Kubernetes 1.32 with Cilium. In addition, before each release three single-node k3s 1.35 clusters are started on GitHub's machines, with Traefik, the community ingress-nginx and Cilium's Gateway API as the ingress; AtlHyper is installed with `size=small`, a batch of requests is sent, and the figures it shows are compared with what was sent. A fourth one takes in a machine from outside, cuts its connection for a while and checks that nothing is lost or counted twice, and that its scripts, containers and logs are seen. The rest of this table comes from the documentation of those products and from tests without a real cluster, so tell us when something differs.

#### Common settings

All settings are explained in `deploy/helm/atlhyper/values.yaml`. To change one later, add it to the command under [Upgrade](#upgrade), such as `--set station.rbac.readOnly=true`.

| Value | Default | Description |
|-------|---------|-------------|
| `telemetry.enabled` | `true` | `false` installs only the Master and the Station without its Collector and ClickHouse: resources, incidents, changes and operations work; traces, logs, metrics and SLO are not available |
| `station.rbac.readOnly` | `false` | `true` lets the Station only read: restart, scale, update image, set resources, delete Pod and cordon are refused |
| `station.rbac.readSecrets` | `true` | `false` takes away the permission to read Secrets: the web UI then has no list of Secrets, cannot show what is in one, and does not record that one changed |
| `secrets.existingSecret` | - | Use your own Secret instead of generated keys |
| `master.database.type` | `sqlite` | `sqlite`: a file on the volume of the Master. `mysql`: your own MySQL or TiDB, see [below](#keep-atlhypers-own-data-in-your-mysql-or-tidb) |
| `master.database.existingSecret` | - | With `mysql`: the Secret that holds the address of the database under the key `MASTER_DB_DSN` |
| `station.retention` | `168h` | How long traces, logs and metrics are kept. Set it at the first installation; later changes have no effect. For anything older, see [below](#how-far-back-you-can-look) |
| `station.clickhouse.persistence.size` | `20Gi` | Size of the volume for traces, logs and metrics. It can only be increased, see [Upgrade](#upgrade) |
| `station.clickhouse.holdInMemory` | `60s` | How long new data stays in the memory of ClickHouse before it is written to the volume, `10s` to `5m`; `0s` writes it at once. It can be queried all the time, and a normal restart loses nothing. When ClickHouse is killed or the node loses power, this much is lost. Writing at once rewrites the same data again and again, which wears out small SSDs. Not used with an external ClickHouse |
| `station.clickhouse.enabled`, `station.clickhouse.externalEndpoint`, `station.clickhouse.externalPassword` | `true`, -, - | Use an existing ClickHouse (`host:9000`, without TLS; one database per cluster). The password is required |
| `agent.nodeExporter.enabled`, `agent.nodeExporter.existingAddress` | `true`, - | Use the node_exporter you already have, see [below](#use-the-node_exporter-you-already-have) |
| `agent.applications.route` | `agent` | `agent`: applications send to the Agent on their node. `station`: straight to the Station, see [when that is needed](#send-data-from-your-applications). `prepare`: for [changing from `station` to `agent`](#upgrade) without a gap |
| `agent.containerLogs.namespaces` | `[]` | Namespaces whose containers' output is collected as logs, see [below](#collect-the-logs-of-containers) |
| `agent.kubelet.enabled` | `true` | How much CPU and memory Pods and containers use and how full volumes are, read by each Agent from the kubelet of its own node; `false` turns this off, and the Agents have no Kubernetes account at all |
| `agent.diskHealth.enabled` | `false` | The health of every disk of the nodes (SMART): how long an SSD will last, whether there are unreadable sectors. Turning it on adds one privileged container per node, see [below](#disk-health) |
| `station.collector.scrape.ingress` | `true` | Requests, error rate and latency at the ingress, for SLO. What is recognised and what you have to turn on: [below](#requests-at-the-ingress) |
| `station.collector.scrape.ciliumEnvoy` | `auto` | Only the Cilium Gateway API among these; `false` leaves it out |
| `station.collector.scrape.ciliumDrops` | `false` | Packets dropped on each node and why, from Cilium's Hubble (its `drop` metric must be on); shown as evidence, never as an alert |
| `station.collector.scrape.middleware` | `true` | The state of databases and caches in the cluster, recognised by their container images: TiDB (with PD and TiKV), and Redis or Valkey without a password. The Station and its Collector connect to their Pods once a minute and only read; they never try a password. Redis with a password, PostgreSQL and MySQL [need a read-only account](#read-only-accounts-for-databases-and-caches) and are listed with what is missing until then. `false`: they are still listed, but nothing connects to them |
| `master.extraEnv` | `[]` | Any variable of the [configuration reference](#configuration-reference), such as [sign-in with an external account](#sign-in-with-an-external-account) or the [mail server](#members-and-passwords). Take passwords from a Secret of your own with `valueFrom` |

#### Use the node_exporter you already have

The Agent reads the node itself, under the same names as node_exporter. It opens no port for this, so your node_exporter can stay as it is. To use yours instead, give its address as seen from the node itself:

```bash
helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values \
  --set agent.nodeExporter.enabled=false \
  --set agent.nodeExporter.existingAddress=127.0.0.1:9100
```

When it listens only on the address of the node, write `'$(NODE_IP):9100'`, with the single quotes: the address is filled in on every node. For IPv6 write `'[$(NODE_IP)]:9100'`.

It must be reachable on the node over plain HTTP and without a password. A node_exporter that runs in the Pod network without a port on the node cannot be used, nor one that is reachable only over HTTPS or with a sign-in. A node without a node_exporter has no hardware metrics.

#### Collect the logs of containers

This is off by default, and applications that send their logs with OpenTelemetry do not need it. For everything else, such as a database, name the namespaces, and the Agents collect what the containers there write to standard output and standard error:

```bash
helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values \
  --set agent.containerLogs.namespaces='{database,shop}'
```

- Leave out namespaces whose applications already send their logs with OpenTelemetry: every line would be stored twice. The namespace AtlHyper is installed in cannot be named.
- Logs that are still on the nodes are collected too, up to 7 days back. While the Station cannot be reached, the Agents wait and then continue where they stopped; lost is only what the node has removed by then, such as the files of deleted Pods.
- Every line is one entry, so a stack trace becomes several. The level is filled in only when the line states it in a common form (JSON, `level=…`, klog, `[time] [LEVEL]`).
- On the Logs page, find them by namespace: they have no service name. For the same reason they do not count when AtlHyper looks for a rise in error logs.
- Reading them needs Operator access or higher, the same as the logs of a Pod, see [Permission levels](#permission-levels). Viewers see how many there are, not the text. Check what your containers print before you name a namespace.
- The Agents then also mount `/var/log/pods` of the node read-only, and their Collector gets the group root, which these files belong to. On every node they remember under `/var/lib/atlhyper-agent` how far they have read.

The list replaces the previous one. `--set agent.containerLogs.namespaces=null` turns it off again.

#### Requests at the ingress

The SLO page needs the number of requests, the errors and the latency at the ingress. The Station finds these three by themselves, in any namespace, and collects from all of them if you use more than one:

| Ingress | What you have to do |
|---------|---------------------|
| Traefik, also the one k3s brings along | Nothing: its metrics are on by default |
| The community ingress-nginx, also the one of RKE2 | Turn its metrics on, see below. Note that it is no longer maintained since March 2026 |
| Cilium, as the Gateway API | Nothing: the metrics of its Envoy are on by default |

ingress-nginx is installed with its metrics off. When you installed it with its Helm chart:

```bash
helm upgrade ingress-nginx ingress-nginx --repo https://kubernetes.github.io/ingress-nginx --version <version> \
  --namespace ingress-nginx --reuse-values --set controller.metrics.enabled=true
```

When you applied its manifest instead, add `--enable-metrics=true` to the arguments of the controller and a container port named `metrics` with the number 10254. The page Environment gives the command with your names filled in.

- The domains come from Ingress, HTTPRoute and the IngressRoute of Traefik.
- Traefik writes a backend as one name put together from several parts. The Station compares it with the Services and routes of the cluster. What fits none, or more than one, is listed as an unknown backend and is not judged.
- When no Pod of a Service is left, Traefik answers 503 without counting the request for that Service. The error rate does not show it; the external probe does.
- gRPC reports its errors with status 200, so at the ingress they count as successful. The error rate of the service, from traces, is right.
- Traefik sorts latency into four classes only (up to 0.1, 0.3, 1.2 and 5 seconds). P95 is then an estimate, is marked as such, and an entry is called slow only when the classes prove it. Finer classes make it exact; with the Helm chart of Traefik set `metrics.prometheus.buckets`, on k3s apply:

```yaml
apiVersion: helm.cattle.io/v1
kind: HelmChartConfig
metadata: { name: traefik, namespace: kube-system }
spec:
  valuesContent: |-
    metrics:
      prometheus:
        buckets: "0.005,0.01,0.025,0.05,0.1,0.25,0.5,1,2.5,5,10"
```

If a NetworkPolicy protects the namespace of the ingress, let the Pods of the Station reach its metrics port.

#### Read-only accounts for databases and caches

PostgreSQL, MySQL, MariaDB and Redis with a password are recognised in the cluster, but their own numbers (connections, throughput, hit rate, size, replication) need a read-only account. Open one on the Middleware page: the three steps are written out there, ready to paste; this is the same. Without an account they are still listed, and nothing else is affected. Databases outside the cluster are not covered here: traces only show who uses them and how slow they are.

1. Sign in to it as an administrator (to the primary, if it has replicas) and create the account. Replace `CHANGE_ME` with a password of your own; letters and digits only is the least trouble.

PostgreSQL:

```sql
CREATE USER atlhyper WITH PASSWORD 'CHANGE_ME';
GRANT pg_monitor TO atlhyper;
```

MySQL:

```sql
CREATE USER 'atlhyper'@'%' IDENTIFIED BY 'CHANGE_ME';
GRANT PROCESS, REPLICATION CLIENT ON *.* TO 'atlhyper'@'%';
GRANT SELECT ON performance_schema.* TO 'atlhyper'@'%';
```

MariaDB:

```sql
CREATE USER 'atlhyper'@'%' IDENTIFIED BY 'CHANGE_ME';
GRANT PROCESS, REPLICA MONITOR ON *.* TO 'atlhyper'@'%';
GRANT SELECT ON performance_schema.* TO 'atlhyper'@'%';
```

Redis (once on every instance; unless it is also in its config file, again after each restart):

```
ACL SETUSER atlhyper on '>CHANGE_ME' resetkeys resetchannels -@all +info
```

For Redis you can also use the password it already has: leave out the `username` line in the next step.

2. Put it in the Secret `atlhyper-middleware` (the name is fixed) in the namespace of the Station. The keys are `<kind>.<namespace>.<name>.username` and `….password`: the kind is `postgresql`, `mysql` (MariaDB too) or `redis`, and the name is the one on the Middleware page. If it only accepts encrypted connections, add `….tls=true` (encrypted, but the certificate is not verified).

```bash
kubectl create secret generic atlhyper-middleware -n atlhyper \
  --from-literal='postgresql.shop.orders-db.username=atlhyper' \
  --from-literal='postgresql.shop.orders-db.password=CHANGE_ME' \
  --dry-run=client -o yaml | kubectl apply --server-side --field-manager=postgresql.shop.orders-db -f -
```

Each one has its own `--field-manager`, so adding a second one later keeps the first.

Nothing needs a restart: the numbers are there in about two minutes, and other data keeps flowing. The same goes for changing an account later.

- **What it can see**: only status; nothing above lets it read tables or keys. `pg_monitor` and `PROCESS` can see the statements others are running; AtlHyper does not collect them
- **Where the account lives**: only in that Secret, mounted into the Station Pod, so the Station needs no permission to read Secrets. It never reaches the Master, a database, the API or a log
- **Changing the password**: change it in the database, then repeat step 2 with the new one. If you forget the Secret, you are told once about any that used to report
- **Mistakes**: a wrong namespace or name, a placeholder password or stray spaces are pointed out on the Middleware page; they never keep the Station from starting
- **Removing it**: take the entries out of the Secret (or `kubectl delete secret atlhyper-middleware -n atlhyper` for all of them), then `DROP USER` in the database (`ACL DELUSER atlhyper` in Redis). Uninstalling AtlHyper leaves this Secret in place

```bash
kubectl patch secret atlhyper-middleware -n atlhyper --type=json -p '[
  {"op": "remove", "path": "/data/postgresql.shop.orders-db.username"},
  {"op": "remove", "path": "/data/postgresql.shop.orders-db.password"}]'
```

#### Machines outside the cluster

Virtual machines, bare metal and workstations can be watched next to a cluster. For each of them you see CPU, memory, disks, network and temperature, what is wrong with its hardware and when its disk will be full, whether its scripts ran, its Docker containers and its logs. You are told when no data comes from it any more, when a script fails or does not run, and when a container stops. Applications on it that use OpenTelemetry show up as services, with their traces and errors, when you choose so.

1. On the page Infrastructure, choose "Add a machine". This needs an Admin. Give it a name, the cluster it is shown under, and choose what to collect: the system log, Docker containers, traces of applications, more log files.
2. Sign in to the machine and run the command you are given:

```bash
curl -fsSLo atlhyper-machine.sh https://atlhyper.example.com/machines/install.sh && sudo sh atlhyper-machine.sh --to https://atlhyper.example.com --token atlm_...
```

3. The dialog says so when the first data has arrived, normally within a minute.

The address in the command is the one AtlHyper is open at in your browser, or `MASTER_PUBLIC_URL` when that is set. You can change it in the dialog: it has to be one the machine can reach, so not `localhost`. The machine connects to the Master, and nothing connects to the machine: it needs no open port and can be behind a router. An IP address with a port works as well as a domain name. With `http://`, the token, the metrics and the logs can be read on the way, so use that only on a network you trust.

| | |
|---|---|
| What is installed | The AtlHyper Agent: one program and one systemd service. It is downloaded from the Master, not from the internet, and compared with a checksum; it has the libraries of node_exporter and the OpenTelemetry Collector in it. The service runs as the system user `atlhyper-machine`, without any privileges unless you choose containers. A second service, which is not running otherwise, replaces the program when it is updated, see [Permissions and ports](#permissions-and-ports); a third one runs for a moment every hour and reads [disk health](#disk-health). A small command, `atlhyper-run`, is for scripts started by cron. A node_exporter or Collector that is on the machine already is neither used nor changed |
| What it takes | About 29 MB of download, 100 MB of disk and 25 MB of memory. Never more than 250 MB of memory, whatever applications send and however much is waiting: before it gets there it first stops taking what applications send, and the metrics of the machine come last. With containers, Docker itself also uses more memory while it is asked about them, about 110 MB on a machine with 1 GB, most of it in swap. While the Master cannot be reached, up to 300 MB more disk for what waits: 200 MB of metrics, enough for about half a day, and 100 MB of logs; the same again with containers, and 150 MB with traces of applications. The machine must have 800 MB free for the installation, with containers 400 MB more, with traces of applications 200 MB more |
| What is sent | Every 15 seconds the metrics of the machine: figures, and the names of the system, disks, network cards and the programs that use the most ([you can turn these off](#which-programs-use-the-most)). About once a minute when the timers of systemd last ran and how that went. The rest is what you choose: the system log (warnings and above, everything, or nothing), the containers of Docker and their logs, and log files you name. At most 1 MB of logs per machine and minute is kept; the page of the machine says how much was not |
| What it may read | For the system log the service is in the group `systemd-journal`. **Only the log files that were chosen when the command ran on the machine are read.** They are written down in `/etc/atlhyper-machine/files`, which only root can change; the command shows them. A link that somebody puts next to them and that leads elsewhere is not followed. A log file you name has to be readable by other users; on Debian and Ubuntu, one that only the group `adm` may read works as well. What cannot be read is shown on the page of the machine. What was in a file before you named it is not sent, only what is written from then on. **Containers need much more:** the service may then use the socket of Docker and read any file, which is as much as root may do. If you do not want that, take the tick off "Docker containers", and run the command once more if they were chosen before Since Linux 5.13 the service also shuts itself out of everything else when it starts (Landlock): of your files it can then only read those in the directories of the chosen log files, even with the privilege it gets for Docker. When such a directory is replaced by another one, it starts again by itself, once. |
| What it needs | Linux with systemd 235 or later on amd64 or arm64, or a Mac (see "On a Mac" below); a connection to the Master, and a clock that is right |
| Not supported | Windows, Macs with an Intel processor or with macOS 12 or older, and Linux without systemd, such as Alpine |

- **No data any more.** After 5 minutes you get a notification, also when the machine was only switched off or cut off from the network: from outside these look the same. Machines that stop together make one notification. For a machine that is off at times, tick "This machine is sometimes off": it is then only recorded. Time in which the Master or the Station was away does not count.
- **The Master cannot be reached for a while.** The machine keeps its data and sends it afterwards. There is one exception: a proxy in front of the Master that answers by itself with a code other than 429, 502, 503 or 504, such as the 530 of Cloudflare when its tunnel is down. The Agent takes such an answer as final, and the data of that time is lost.
- **Change what is collected.** On the page of the machine, or in its menu under Settings, Clusters, choose "Change what is collected". The machine picks it up by itself within a minute. To read a file less is enough to change it here; to read one more, or when something needs more access than the service was given, such as containers, the page asks you to run `sudo /opt/atlhyper-machine/bin/atlhyper-agent update` on the machine; it uses the address and the token it has, and checks the installation script before running it, see [Permissions and ports](#permissions-and-ports).
- **Update.** After the Master is upgraded, the page of each machine, and "Clusters" under "Settings", say which version it runs and whether there is a newer one. When an administrator presses "Update", the machine downloads it, checks the signature and puts it in place. That takes a few seconds, and nothing that has not been sent yet is lost. If no metrics arrive from the new one within three minutes, the machine goes back to the previous one by itself, and the page says why. "Update all" goes from one machine to the next and stops at the first that fails. With "Update automatically" the machines do this themselves after every upgrade of the Master; it is off by default. If the version that the Master carries is not signed, as in images you build yourself, run `sudo sh atlhyper-machine.sh --update` on the machine instead; that always works. Machines that were installed before this existed have to run it once to get it.
- **Machines set up with an earlier version** run several programs and services instead of one. They keep working. Run the command shown on the page of the machine once to switch: what has not been sent yet and how far the logs were read is taken over, nothing is lost or sent twice, and the old services and programs are removed.
- **Scripts started by systemd timers** show up by themselves, with when they last ran and whether that succeeded. How long they took and the exit code are not known. The timers that come with the system are folded away and only shown when they fail.
- **Scripts started by cron** show up when you put `/usr/local/bin/atlhyper-run`, a name and `--` in front of the command. The script itself stays as it is, and so do its output and its exit code. For scripts of a user other than root, run `sudo atlhyper-run --allow <user>` once.

```
0 * * * * /usr/local/bin/atlhyper-run sync-orders -- /srv/sync-orders.sh
```

- **A script failed, or did not run.** Both make a notification. How often a script runs is worked out from its recent runs, after 3 runs and a whole day of watching; it counts as missed when half its usual interval has passed since it was due, at least 10 minutes and at most 6 hours. Scripts that run at irregular intervals or once a month are not judged, and time in which the machine was off does not count. In the menu of a script you can turn its alerts off.
- **A container stopped.** You are told when a container that usually stays up has stopped and, after 5 minutes, has neither started again nor been removed. It counts as one that stays up after 10 minutes when Docker Compose started it, otherwise after a day. Whether it exited or someone stopped it looks the same from outside. One-off containers, containers without a name, groups that stop together and containers that do not start after a reboot are not reported.
- **Logs.** On the page Logs, choose the machine at the top right. This needs an Operator, like the logs of Pods, and is noted in the audit log. The detection of more error logs than usual does not look at machines.
- **A new token.** Under Settings, Clusters, open the menu of the machine and choose "Issue a new token", then run the new command on the machine. The old token stops working right away. The token can only send the data of this one machine and cannot read anything.
- **The address of the Master has changed.** Run the command with the new address; issuing a new token gives you one. Nothing is downloaded again, and what still waits is sent to the new address.
- **Remove it.** On the machine run `sudo sh atlhyper-machine.sh --remove`, which removes the AtlHyper Agent and nothing else: a node_exporter or Collector you installed yourself keeps running, and none of its files are touched. Only `atlhyper-run` stays while a crontab still uses it, because those scripts would stop running without it; the command lists the files. In AtlHyper choose "Revoke and remove" in the menu of the machine. Metrics and logs already stored are kept as long as all others.

**On a Mac.** Apple silicon and macOS 13 or later. It is the same command, and there is no system to choose.

| | On a Mac |
|---|---|
| What you see | The model, CPU, memory, which programs use the most of these two, disks, network, temperature if the Mac reports one, and the log files you choose. Memory and the temperature of the CPU are only shown, not judged: high figures are normal on macOS |
| What cannot be collected | The system log, scripts, Docker containers and traces of applications. There are also no figures for the disk activity of each program, for memory pressure, for how long a disk was busy or waited for, and for how often a network card lost its link |
| What is on the machine | The program in `/opt/atlhyper-machine`, settings in `/etc/atlhyper-machine`, data in `/var/db/atlhyper-machine` and `/var/db/atlhyper-machine-run`, its own log in `/var/log/atlhyper-machine`. Two launchd services, `atlhyper-machine-agent` and `atlhyper-machine-update`. The user `_atlhyper`, which runs the program and cannot sign in |
| Memory | launchd cannot set a limit as systemd does. The program limits itself, and the page of the machine shows how much it uses |

1. **Install.** Paste the command into Terminal and enter the password of the Mac once. It ends with `Done: the AtlHyper Agent is installed`.
2. macOS says that background items were added. That is the Agent: leave it switched on under Login Items.
3. **Update.** Choose "Update" on the page of the machine, as on Linux.
4. **Remove.** Run `sudo sh atlhyper-machine.sh --remove`, then choose "Revoke and remove" in AtlHyper.

Log files are easiest under `/Users/Shared`. macOS keeps background programs out of Documents, Desktop, Downloads and external disks. For a log there, open System Settings → Privacy & Security → Full Disk Access, choose "+", press ⌘⇧G and enter `/opt/atlhyper-machine/bin/atlhyper-agent`. If the log stops after an update, add it again. With FileVault switched on, no data comes after a restart until somebody unlocks the Mac.

**Applications on the machine.** Tick "Traces of applications (OpenTelemetry)" when you add the machine or later. The machine then takes OpenTelemetry on port 4318 (HTTP) and 4317 (gRPC). When one of them is in use it takes 14318 and 14317, or 24318 and 24317; the command and the page of the machine show the right ones. It listens on 127.0.0.1 and on the address Docker gives to the machine, not on the network. An application needs three environment variables, no address of AtlHyper and no token:

```bash
# running directly on the machine
export OTEL_SERVICE_NAME=orders
export OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318
export OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf

# started with docker run
docker run --add-host=host.docker.internal:host-gateway \
  -e OTEL_SERVICE_NAME=orders \
  -e OTEL_EXPORTER_OTLP_ENDPOINT=http://host.docker.internal:4318 \
  -e OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf \
  your-image
```

```yaml
# started with Compose
services:
  orders:
    extra_hosts: ["host.docker.internal:host-gateway"]
    environment:
      OTEL_SERVICE_NAME: orders
      OTEL_EXPORTER_OTLP_ENDPOINT: http://host.docker.internal:4318
      OTEL_EXPORTER_OTLP_PROTOCOL: http/protobuf
```

- **When containers cannot connect,** a firewall on the machine may be in the way. With ufw: `sudo ufw allow proto tcp from 172.16.0.0/12 to 172.17.0.1 port 4317,4318`.
- **What you see.** The service is in the list of services, on the dependency map, in traces, errors and logs, with the machines it runs on. On several machines it is one service. Calls between it and services in the cluster are followed in both directions. It has no Pods, releases or restarts. Everybody sees its numbers; traces and logs need a Viewer, like those of services in the cluster.
- **It never mixes with the cluster.** A service on a machine is always a different one from a service of the same name in the cluster, whatever the application says about itself. Its namespace starts with `_outside`.
- **How much.** Of each machine and minute, at most 5 MB of traces (about 10,000 spans), 1 MB of metrics and 1 MB of logs sent by applications are kept, before compression, and at most 50 different services. The page of the machine says how much was not kept. Of the metrics only those of applications are taken: requests, database pools, the runtime, calls to AI models.
- **Alerts.** Failing and slow requests are noticed like in the cluster. When the machine itself sends nothing any more there is one notification, for the machine, and none for the services on it.

A machine is not a node: it does not count in the totals of the cluster. Nodes need none of this, because the Agent is on them already.

#### Which programs use the most

The page of a node and of a machine lists the programs that use the most CPU, memory and disk, now or at the moment you point at in the chart. An incident about one of these also names the programs that used it most when it started.

- **Only names are read.** The name of the program or script, and of the service or container it runs in. Never what comes after it in a command: there can be passwords in it. On a node, all Pods together are one row.
- **Who can see it.** Viewer access or higher, see [Permission levels](#permission-levels).
- **Turn it off.** It is on by default. For a machine outside the cluster choose "Change what is collected" on its page: it follows within a minute, without running a command. For the nodes set `agent.programUsage.enabled=false`. Nothing about programs is read there any more; what is already stored stays until it is as old as the other metrics that are deleted.

#### Disk health

Every disk keeps a record of how it is doing (SMART). On the page of a node and of a machine, the tile of each disk shows:

- For an SSD: how much of its life is used, about how long it will last if you go on writing as you do now, how much has been written in all, and how many spare blocks are left.
- For a hard disk: how many sectors cannot be read, and how long it has been powered on.
- For both, the temperature.

Whether a software RAID (mdadm) has lost a disk, the state of ZFS pools and the number of memory errors corrected appear on machines that have them; you do not have to turn anything on for these.

**You are notified when something is failing.** A disk says it is about to fail, it can only be read, the number of unreadable sectors grows, a software RAID or a ZFS pool has lost a disk, or the memory had errors that could not be corrected. Also when 90% of the life of a disk is used, or it will be used up within three months at the present rate. What was already like this when it was first seen is marked on the page, but you are not notified.

- **Nodes of the cluster: off by default.** Set `agent.diskHealth.enabled=true` to turn it on. Every node then has one more Pod, `atlhyper-agent-disks-…`, which requests 5m CPU and 48 MiB of memory. Its container is privileged: disks answer only root, and Kubernetes lets only privileged containers open a disk. This is why it is separate, and the Agent still has no privileges. It has no Kubernetes account, and the network policy does not let it connect to anything. Once an hour it reads the disks and writes one file on the node, which the Agent sends.
- **Machines outside the cluster: on from the start.** On a machine you installed earlier, run the command on its page once more. Another systemd service reads the disks: it runs as root once an hour and then ends, can only read the disks, and has no network. If you do not want it, run `sudo systemctl disable --now atlhyper-machine-disks.timer` on that machine; running the install command again turns it back on.
- **It only reads.** It reads the model, the size and what the disk has recorded. It writes nothing to a disk, changes no setting and starts no self-test. Serial numbers are not stored and not sent.
- **It does not wake a hard disk that is asleep.** A disk that nobody has used since the last time is left alone. One that has been used is first asked whether it is asleep, and if it is, it waits for the next time. The page says when the figures were read.
- **Some disks cannot be read.** These are the disks of virtual machines, SAS disks, disks behind a RAID controller, disks on the network, and the disks of a Mac. Disks on USB are not read either, because some enclosures disconnect when asked. The page says which disk it is and why.

#### How far back you can look

| What | Kept for |
|------|----------|
| Traces, logs, errors, and metrics per minute | 7 days (`station.retention`) |
| CPU, memory, load, temperature, network and every disk of each machine; requests, failures and latency of each service; availability and latency of each domain | 90 days per hour, 1 year per day |

Anything older than 7 days is kept by the Master itself: once an hour it writes the lowest, average and highest values to its own volume. There is nothing to turn on, and no switch.

- **Where to see it.** On node, machine and service pages, pick “90 days” or “1 year” at the top. The SLO page goes back 90 days, and a domain can be judged over 30 or 90 days: use “Edit target” and change the rolling window. In the capacity forecast, the charts of node memory and partitions continue to the left with older values; the forecast still uses only the last 30 days. The AI can answer questions such as “how was last month?”.
- **It builds up from the day you install this version.** The 7 days still available are filled in at that point, and nothing before that. The charts say from which day there is data. Days without data stay blank: they count neither as 0 nor as fine.
- **What you cannot see.** Older data has only values per hour and per day, not the minute or the request. Individual endpoints, programs and log lines have nothing older either.
- **How much room it takes.** 5 machines, 15 services and 14 domains need about 17 MB for a full year; the volume of the Master is 1 GiB. Backups include it and grow by the same amount.
- **How long it is kept cannot be changed.** 90 days and 1 year are fixed, and whatever is past them is deleted every hour. `station.retention` only covers the 7-day part, and only works at the first installation.
- **No gap when the Master was down.** When it starts again it fills in the hours it missed, as long as that was no more than 7 days.

#### Size

The full installation requests 1 CPU and 2.7 GiB of memory, plus 70m CPU and 128 MiB per node, and 21 GiB of volumes; without telemetry 0.3 CPU, 192 MiB and 1 GiB. With `size=small` it requests 0.23 CPU and 0.7 GiB of memory, plus 20m CPU and 88 MiB per node; the volumes stay the same.

| Your machines | Choose | What it means |
|---------------|--------|---------------|
| One or a few with 4 to 8 GB of memory, up to about 500 Pods and a few dozen services | `--set size=small` | Everything together may use at most 2.8 GiB on the machine that runs all of it |
| At least 16 GB on the machine that runs the Station, up to 3,000 Pods | the default | The Station alone may use up to 11.5 GiB, almost all of it for ClickHouse and the Collector |
| More Pods | the default with higher limits | See the second table |

Machines with 2 GB are too small. On a simulated cluster with 120 Pods and 20 services that send traces, the Master peaked at 87 MB and the `station` container at 43 MB; with 500 Pods and 50 services at 90 and 107 MB. ClickHouse and the Collector have not been measured on such a small machine yet. `size=small` replaces only the values you have not changed, and `--set size=` returns to the default.

How much is really used depends on what your applications send. On a cluster with 4 nodes and about 180 Pods, shortly after the installation and before any application sent data, the programs held this much memory: Master 38 MiB (it did not serve the web UI yet, which adds about 4 MiB), Station 306 MiB and each Agent 42 MiB. Later, with 9 application services sending data, a single reading of `kubectl top`, which also counts cached files, showed about 620 MiB for the Station (`station` 56, `collector` 194, `clickhouse` 373) and 50 to 70 MiB for each Agent, which also collected the container logs of one namespace. Take these as rough figures: the Agents have read the kubelet only since then, which adds an estimated 10 MiB each. Passing on the data of applications costs the Agent little: 5,000 spans per second took about 5% of one CPU core and 90 MiB in all, measured once on one machine. With thousands of spans per second raise `station.clickhouse.resources` and `station.collector.resources`.

Memory of the `station` container and the Master by cluster size:

| Pods in the cluster | `station.resources.limits.memory` | `master.resources.limits.memory` | What was measured |
|---------------------|---------------------------------|--------------------------------------|-------------------|
| Up to 3,000 | `512Mi` (default) | `512Mi` (default) | At 3,000 Pods the `station` container ran with 384 MiB and the Master with 512 MiB |
| 6,000 | `1Gi` | `1Gi` | Without a limit the `station` container peaked at 944 MB. The Master ran with 512 MiB, with almost nothing to spare |
| 10,000 | `2Gi` | `1Gi` | With 1 GiB the `station` container was killed; without a limit it peaked at 1,574 MB and the Master at 795 MB |

Measured on a simulated cluster without telemetry, one to two minutes per size, with v3, where the program of the `station` container was the Agent. With telemetry it needs more; how much more has not been measured, so leave room. `GOMEMLIMIT` is set to 90% of each limit, so it follows the limit you choose.

#### Permissions and ports

**What the Station may do.** It can read every object it shows, including the contents of Secrets, and by default can restart, scale and change workloads, delete Pods and cordon nodes. `station.rbac.readOnly=true` takes away the changes, `station.rbac.readSecrets=false` the Secrets. The permissions belong to the Pod: its Collector has the same ones, ClickHouse gets none. The Agents have an account of their own that can read the usage figures of the kubelet and nothing else; only their Collector gets its token, and it connects only to the kubelet of its own node.

**What the Master can make a machine outside the cluster do.** It says what to collect: the system log, containers, log files, what applications send, and only within the permissions given at installation. Of log files it only gets those that were chosen when the command ran on the machine: the Agent compares with a list that only root can change, so whoever takes over the Master cannot have other files read. With containers chosen, that is all log files of containers; with the system log chosen, all of it. It can also ask the machine to replace the AtlHyper Agent with a newer version. Nothing else: there is no way to send commands, or to make the machine run any other program. A second service on the machine replaces the program. It is root, is not running otherwise, has no network and takes no arguments. It goes by the signature alone: the public key is built into the program, and the private key is only in the pipeline that makes our releases. It first copies the downloaded program to a place that only root can write to, and then checks that copy. It refuses what is not signed, was changed, is for another kind of machine, or is not newer than what is installed. So whoever takes over the Master, or the unprivileged service on the machine, can at most make the machine install a newer version that we have released. If you do not want this, add `--no-remote-updates` to the command when installing: that service is then not installed, and updates need the command on the machine. Running it once with `--remote-updates` allows them again. **The installation script** comes from the Master too, and runs as root. The first time there is nothing on the machine that could check it: at that moment you are trusting the Master. Later, `sudo /opt/atlhyper-machine/bin/atlhyper-agent update` runs it again: the installed program gets the script, checks the same signature, and runs it only when that is right and the script is not older than the program. The script contains the checksums of the programs, so what it downloads is checked as well. In three cases the page gives you a command that downloads the script, and that one checks nothing, like the first time: when the script of the Master is not signed, as in images you build yourself, or is older than the program on the machine; when the program is from before this existed, or does not know the key the script is signed with; and when you issue a new token. If a machine that had the short command is suddenly given the other one, find out why before you run it.

**What can be reached.** The port of the Master with the web UI and the API (8080) can be reached by every Pod of the cluster, and from outside once you publish it; what a request may see and do depends on who is signed in. On the same port, under `/ingest`, [machines outside the cluster](#machines-outside-the-cluster) send their metrics, their logs and what the applications on them report, each with a token of its own that allows nothing else. What applications send goes to the Agents, see below. Network policies allow only the Station to reach the port that receives its reports (8081). On the Station they leave open only the two ports that receive telemetry (4317 and 4318), to every Pod of the cluster and without a sign-in. They take effect only if the cluster's network plugin enforces NetworkPolicy.

**ClickHouse** has no password and listens only inside the Pod of the Station. Whoever may run `kubectl exec` there can read all traces, logs and metrics.

**The Agents** use the network of their node. Two of their ports listen only on its loopback address (19133 and 19888). The two that take the data of applications (19317 and 19318) listen on the address of the node, where every machine in the same network can try to connect, and a network policy cannot protect them. So the Agent looks at where each connection comes from: only the node itself and the Pods on it are let in, without a sign-in. Everything else, other nodes included, is disconnected before a single byte is read. `agent.ports` changes the numbers, and `agent.applications.route=station` closes these two.

`/proc`, `/sys` and the file system of the node are mounted read-only, and the Agent does not run as root. [Collecting container logs](#collect-the-logs-of-containers) needs the group root, which the log files belong to. When it starts, the Agent shuts itself out of everything it does not need (Landlock, part of Linux since 5.13): of the node it can then read `/proc`, `/sys` and the logs of the containers, and no other file, even if somebody took it over. Its first log line says whether this worked. Where the kernel does not have it, the Agent runs all the same; while container logs are collected it could then read every other file of the node that this group may read. With `agent.nodeExporter.enabled=false` and your own node_exporter the file system of the node is not mounted at all.

With [disk health](#disk-health) turned on, every node also has one privileged container, separate from the Agent. The Agent only reads the one file it writes.

#### Keep AtlHyper's own data in your MySQL or TiDB

Users, settings, incidents and reports are kept in a SQLite file on the volume of the Master by default. Nothing has to be set up for it, and for most installations that is enough. If you already run and back up a MySQL or a TiDB, you can keep them there instead. Traces, logs and metrics are not part of this: they are always in ClickHouse.

Tested with MySQL 8.4 and TiDB 8.5. Other versions have not been tested.

**1. Create the database and a user.** You create the database, AtlHyper creates the tables, so the user must be allowed to create, change and drop tables in it:

```sql
CREATE DATABASE atlhyper;
CREATE USER 'atlhyper'@'%' IDENTIFIED BY '<password>';
GRANT ALL ON atlhyper.* TO 'atlhyper'@'%';
```

On TiDB, run one more statement as an administrator **before AtlHyper starts for the first time**:

```sql
SET GLOBAL tidb_enable_check_constraint = ON;
```

By default TiDB ignores the constraints that say which values a column may hold: those written when the tables are created are dropped, and turning the setting on later does not bring them back. AtlHyper works without them, with one check less, and says so in its startup log.

**2. Put the address into a Secret** in the namespace of AtlHyper, under the key `MASTER_DB_DSN`:

```bash
kubectl create namespace atlhyper
kubectl -n atlhyper create secret generic atlhyper-database \
  --from-literal='MASTER_DB_DSN=atlhyper:<password>@tcp(<host>:3306)/atlhyper'
```

The port of TiDB is usually 4000. The address contains the password: do not write it into a values file.

**3. Choose it when installing:**

```bash
helm install atlhyper ./deploy/helm/atlhyper \
  --namespace atlhyper \
  --set clusterId=my-cluster \
  --set master.database.type=mysql \
  --set master.database.existingSecret=atlhyper-database
```

For TiDB the type is `mysql` too. The Master then has no volume of its own, and `master.persistence` is not used.

Afterwards:

- **Backups are yours.** Use the tools of that database, such as `mysqldump`. The `backup` and `restore` commands of AtlHyper only handle SQLite and refuse here. Besides the database, keep `MASTER_ENCRYPTION_KEY`: without it the credentials stored in the database cannot be decrypted.
- **Back up before every upgrade.** A new version upgrades the tables when it starts. It does not keep a copy, it only says so in the log.
- **Time limits.** When the server does not answer for 30 seconds, the statement fails. On a slow network set your own at the end of the address, such as `…/atlhyper?readTimeout=60s&writeTimeout=60s`. Upgrading the tables has no limit.
- **After changing the Secret**, for example a new password, restart the Master: `kubectl -n atlhyper rollout restart deployment/atlhyper-controller`.
- **Still only one Master.** The latest state of the clusters is in its memory, also with MySQL.
- `reset-password` works as before.

**Changing from SQLite**: nothing is copied. After the change the Master starts with an empty database, and users, settings and incidents start over. The old volume is not deleted: set `master.database.type` back to `sqlite` and clear `existingSecret` to use it again. The same holds the other way round.

#### Back up

Do this before every upgrade. With [your own MySQL or TiDB](#keep-atlhypers-own-data-in-your-mysql-or-tidb) these commands refuse: back that database up with its own tools.

```bash
kubectl -n atlhyper exec deployment/atlhyper-controller -- ./atlhyper-controller backup /app/data/backups/<name>
kubectl -n atlhyper exec deployment/atlhyper-controller -- tar czf - -C /app/data/backups <name> > atlhyper-<name>.tar.gz
kubectl -n atlhyper get secret atlhyper-secrets -o yaml > atlhyper-secrets.yaml
```

The Master keeps running. The backup holds users, settings, incidents, the audit log and the [history per hour and per day](#how-far-back-you-can-look), not the telemetry in ClickHouse. It is written to the Master's own volume, and the second command copies it to your machine, because a lost volume takes its backups with it. Do not write it to `/tmp`: that directory is emptied when the Pod is replaced. The keys are not in the backup, and without them stored credentials cannot be decrypted; the third command saves them in readable form, so keep that file safe. Old backups are not deleted, and `<name>` must be new each time.

#### Upgrade

From v3, read [Upgrade from v3](#upgrade-from-v3) first.

```bash
git pull
helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values
```

Applications keep the same address in every version. To change `agent.applications.route` from `station` to `agent` without a gap, do it in two steps: first set it to `prepare` and wait until `kubectl -n atlhyper rollout status daemonset atlhyper-agent` is done, then set it to `agent`. The first step opens the ports on every node, the second changes only the Service. In one step the change also works, but applications on a node cannot send until its Agent has been replaced. The way back to `station` is one step.

After `git pull` the chart installs the newer version. If you set `image.tag` yourself, it is kept: add `--set image.tag=<new-tag>`, or `--set image.tag=` to return to the version of the chart.

**While the Station restarts, nothing is lost as long as the Agents have room.** An upgrade usually restarts it. Deleting its Pod on a cluster with 4 nodes, so that it started again on another node, took about 13 seconds; it takes longer when the images have to be pulled first. The Agents keep the metrics of nodes and Pods in memory for up to 15 minutes and send them afterwards. What applications send they keep too, about 50,000 spans per node with the default limit of 512 MiB, less with `size=small`; when that is full, the SDK has to send again. Container logs, if you collect them, wait in the files on the nodes.

**While an Agent restarts**, applications on its node cannot send for a few seconds, and what arrives depends on whether their SDK sends again. An Agent that restarts while the Station is away loses what it holds.

**When ClickHouse cannot store anything**, for example because its volume is full, the Station holds what it receives in memory and tries again for up to a day. Once its queue is full it takes in nothing more, and every sender has to send again: the Agents hold the metrics of nodes and Pods for up to 15 minutes, container logs wait in the files on the nodes, and what applications send stays in the Agents until they are full; from then on the SDKs send again for as long as they do. An SDK sends in the background, so requests to your applications do not become slower; only stopping an application can take some seconds longer. Open the freshness display at the top of the web UI to see since when data is missing and, once ClickHouse stores data again, what was lost in the last day.

**The web UI cannot be opened while the Master restarts.** Its database allows only one Master, so the old one stops before the new one starts. Pages that are already open say that the connection is lost and continue by themselves.

**What stays the same.** The keys and the volumes: the chart reads the existing Secret, and rendering fails rather than generating new keys when it cannot find it. These values are fixed after the first installation: the release name (the volumes and the Secret are named after it), `clusterId`, `admin.username`, `station.retention`, and the StorageClass of the volumes.

**A backup before the database changes.** When a new version has to change the tables, the Master first writes a backup to its own volume, `/app/data/before-upgrade-v<old schema version>-<time>`, keeps the ones of the last 7 days, and always the last two. [Restore a backup](#restore-a-backup) works with it. When there is no room for it, older ones of these backups are deleted first, never the most recent one; if that is still not enough, the Master neither changes the database nor starts, and the error says how much space it needs. It does not replace your own [backup](#back-up): it is lost together with the volume.

**If you used the MCP endpoint**, it moved: it no longer has a port of its own (`MASTER_MCP_PORT`) and does not use an outside authorization server (`MASTER_MCP_OAUTH_*`). These variables no longer have an effect; the Master mentions them in its log while they are set. Set `MASTER_MCP_ENABLED=true` and `MASTER_PUBLIC_URL`, and change the address in your clients to `<MASTER_PUBLIC_URL>/mcp`. A Service, a route or a host name you added for the old port can go. People who connected through an authorization server have to connect once more, see [Connect Claude](#connect-claude-mcp); tokens of service accounts keep working.

**If people sign in through OpenID Connect**, versions with `MASTER_OIDC_PROVIDER_ID` use another redirect URI. Before the upgrade, add the new one at the provider and set `MASTER_PUBLIC_URL`, as described under [Sign in with an external account](#sign-in-with-an-external-account); until both are right, nobody can sign in that way, or the Master does not start. `MASTER_OIDC_REDIRECT_URL` and `MASTER_OIDC_COOKIE_SECURE` are no longer used. Existing accounts are recognized as long as the issuer stays the same, and are on the [list of members](#members-and-passwords). Addresses that were approved in advance are on it as well; people who were still waiting for approval are not, so add their addresses. When several accounts have the same address, only one keeps it: an external account before one with a password, then the one that signed in last. `MASTER_OIDC_ALLOWED_EMAILS` and `MASTER_OIDC_ALLOWED_DOMAINS` no longer have an effect: the list alone decides.

**Accounts with a username and a password** from before the [list of members](#members-and-passwords) keep both. An email address noted for them at that time was never checked, so it does not work for signing in or for codes yet: once there is a mail server, each of them confirms it, or enters another one, under **My account**. **Settings → Members** shows who has not done so.

**A larger volume.** Volumes can grow when their StorageClass allows it, but never shrink. For the Master the value is `master.persistence.size`.

```bash
kubectl get storageclass    # ALLOWVOLUMEEXPANSION must be true
helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values \
  --set station.clickhouse.persistence.size=40Gi
```

**A new token.** After issuing a new token for the cluster in **Settings → Clusters**, put it into the Secret and restart the Station. `helm rollback` also restores the Secret of that revision: after rolling back past a token change, put the new token in again.

```bash
kubectl -n atlhyper patch secret atlhyper-secrets -p '{"stringData":{"AGENT_MASTER_TOKEN":"<new-token>"}}'
kubectl -n atlhyper rollout restart statefulset/atlhyper-station
```

#### Upgrade from v3

In v3 one Agent per cluster did what the Station does now, next to separate Pods for the Collector, ClickHouse and node_exporter. The upgrade replaces these with the Station and an Agent on every node. The Agents have an account of their own to read how much the Pods use from the kubelet of their node.

- **What stays:** users, settings, incidents and the audit log. The address applications send their data to is the same, so they need no change.
- **What starts empty:** traces, logs and metrics, with everything the pages calculate from them, such as the SLO history. The old volume is neither deleted nor used. Step 4 shows how to keep using it. With an external ClickHouse nothing changes here.
- **What is gone:** the Services `atlhyper-clickhouse` and `atlhyper-node-exporter`, and port 9100 on the nodes. If something of yours reads them, such as Grafana or Prometheus, give it another source first. The Service `atlhyper-web` is gone too: the Master serves the web UI now, at port 8080 of `atlhyper-controller`. The Ingress or HTTPRoute of the chart follows by itself; one you made yourself has to point there.
- **What you have to change:** if people sign in through OpenID Connect, the redirect URI, see [Upgrade](#upgrade).

**1. Check the cluster.** It needs Kubernetes 1.29 or later, and room for a second telemetry volume (20 GiB by default).

**2. Back up** as described under [Back up](#back-up). Without a backup there is no way back to v3.

**3. Save your settings to a file and correct them.**

```bash
helm get values atlhyper --namespace atlhyper -o yaml > my-values.yaml
```

Take out `image.tag` and every `imageTag`: there is no Station image with a v3 tag. Then write the renamed settings under their new names:

| v3 | v4 |
|----|----|
| `controller.*` | `master.*` |
| `agent.*` | `station.*` |
| `collector.*` | `station.collector.*` |
| `collector.scrape.kubelet` | `agent.kubelet.enabled`: the Agents read the kubelet now, each on its own node |
| `clickhouse.*` | `station.clickhouse.*` |
| `clickhouse.retention` | `station.retention` |
| `clickhouse.nodeSelector`, `clickhouse.tolerations`, `clickhouse.affinity` | `station.nodeSelector`, `station.tolerations`, `station.affinity` |
| `collector.nodeSelector`, `collector.tolerations`, `collector.affinity` | `station.nodeSelector`, `station.tolerations`, `station.affinity` |
| `nodeExporter.*` | `agent.nodeExporter.*` |
| `collector.image` | `none`: the Collector is part of the Station image, there is one image less to pull. Installed a version after v3 with `station.collector.image`? Leave that out too, the upgrade stops and says so when it is still there |
| `nodeExporter.image`, `nodeExporter.resources` | `none`: the Agent is one container and reads the node itself; its limits are under agent.collector.resources |
| `nodeExporter.existingService.namespace`, `nodeExporter.existingService.name` | `agent.nodeExporter.existingAddress`: an address instead of a Service, see [above](#use-the-node_exporter-you-already-have) |
| `web` and everything below it | `none`: the web UI is part of the Master, leave these out |

The Collector, ClickHouse and the former Agent are now one Pod, so there is only one `nodeSelector` for them. The other settings keep their names. If you miss one, the upgrade stops before it changes anything and lists every old name with its new one.

**4. Only if you want to keep the old traces, logs and metrics:** add these lines to the file, and stop the old ClickHouse so that two of them never open the same volume.

```yaml
station:
  clickhouse:
    persistence:
      existingClaim: data-atlhyper-clickhouse-0
```

```bash
kubectl -n atlhyper scale statefulset/atlhyper-clickhouse --replicas=0
kubectl -n atlhyper wait --for=delete pod/atlhyper-clickhouse-0 --timeout=5m
```

**5. Upgrade.**

```bash
git pull
helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-values -f my-values.yaml
kubectl -n atlhyper get pods --watch
```

No telemetry is received until the Station is ready. Later upgrades use the short command under [Upgrade](#upgrade) again.

**6. Delete the old volume** once you are sure that you need neither its data nor v3. This cannot be undone. Skip this step if you kept using it in step 4.

```bash
kubectl -n atlhyper delete pvc data-atlhyper-clickhouse-0
```

**With Argo CD**, change the settings in the Application and sync with prune, otherwise the v3 Agent keeps running and reports next to the Station. If you want to keep the old volume, protect it from being pruned first:

```bash
kubectl -n atlhyper annotate pvc data-atlhyper-clickhouse-0 argocd.argoproj.io/sync-options=Prune=false
```

**Back to v3.** The v3 Master does not start with a database that v4 has upgraded, so the backup from step 2 has to be restored: follow [Restore a backup](#restore-a-backup), and instead of its last command run the two below. What was recorded after the backup (incidents, settings, users) is lost. If the old volume is still there, v3 finds its traces, logs and metrics in it again; what the Station received since the upgrade stays in the volume `atlhyper-station-data`, which v3 does not use.

```bash
helm history atlhyper --namespace atlhyper                # APP VERSION shows the last revision with v3
helm rollback atlhyper <revision> --namespace atlhyper
```

#### Restore a backup

```bash
kubectl -n atlhyper scale deployment/atlhyper-controller --replicas=0    # the Master must be stopped
kubectl -n atlhyper wait --for=delete pod -l app.kubernetes.io/instance=atlhyper,app.kubernetes.io/component=controller --timeout=2m
IMAGE=$(kubectl -n atlhyper get deployment/atlhyper-controller -o jsonpath='{.spec.template.spec.containers[0].image}')
kubectl -n atlhyper apply -f - <<EOF
apiVersion: v1
kind: Pod
metadata:
  name: atlhyper-restore
spec:
  restartPolicy: Never
  automountServiceAccountToken: false
  securityContext: { runAsUser: 10001, runAsGroup: 10001, fsGroup: 10001 }
  containers:
    - name: restore
      image: $IMAGE
      args: [restore, /app/data/backups/<name>]
      volumeMounts:
        - { name: data, mountPath: /app/data }
  volumes:
    - name: data
      persistentVolumeClaim: { claimName: atlhyper-controller-data }
EOF
kubectl -n atlhyper wait --for=jsonpath='{.status.phase}'=Succeeded pod/atlhyper-restore --timeout=5m
kubectl -n atlhyper logs atlhyper-restore    # says whether it worked
kubectl -n atlhyper delete pod atlhyper-restore
kubectl -n atlhyper scale deployment/atlhyper-controller --replicas=1    # to go back to an older version, run helm rollback here instead
```

The database that was there is moved to `/app/data/before-restore-<time>` and can be deleted once everything works. An older version does not start with a database that a newer version has upgraded, so `helm rollback` alone is not enough after such an upgrade: restore the backup from before the upgrade first. Change plans that were unfinished when the backup was made are not continued automatically when they are too old; they are marked for a person to check. With an auto-syncing Argo CD application, pause the sync during the restore, otherwise it starts the Master again. A backup kept only outside the cluster has to go back onto the volume before the Master is stopped:

```bash
kubectl -n atlhyper exec -i deployment/atlhyper-controller -- sh -c 'mkdir -p /app/data/backups && tar xzf - -C /app/data/backups' < atlhyper-<name>.tar.gz
```

#### Argo CD and other tools that only render the chart

They cannot read the existing Secret, so `secrets.existingSecret` is required. Create the Secret once:

```bash
kubectl -n atlhyper create secret generic atlhyper-keys \
  --from-literal=MASTER_ADMIN_PASSWORD="$(openssl rand -hex 12)" \
  --from-literal=MASTER_JWT_SECRET="$(openssl rand -hex 32)" \
  --from-literal=MASTER_ENCRYPTION_KEY="$(openssl rand -hex 32)" \
  --from-literal=AGENT_MASTER_TOKEN="atlk_$(openssl rand -hex 32)"
```

The chart cannot see what is inside your own Secret, so Pods keep the old values when it changes. Restart them after changing it:

```bash
kubectl -n atlhyper rollout restart deployment,statefulset -l app.kubernetes.io/instance=atlhyper
```

#### A second installation in the same cluster

For example to try a new version next to the one you use. Give it a namespace and a `clusterId` of its own, and its Agents other ports: on one node only one Pod can use a port, so with the same ports the Agents of the second installation stay `Pending`.

```bash
helm install atlhyper ./deploy/helm/atlhyper \
  --namespace atlhyper-two --create-namespace \
  --set clusterId=my-cluster-two \
  --set agent.ports.health=19233 \
  --set agent.ports.selfMetrics=19988 \
  --set agent.ports.applicationsGrpc=19417 \
  --set agent.ports.applicationsHttp=19418
```

The two run independently: each has its own Master, users, keys and data, and both see the whole cluster. The second one needs the resources under [Size](#size) once more, and receives only the telemetry sent to its own address, `http://atlhyper-otel-collector.atlhyper-two.svc:4317`. With an external ClickHouse, `station.clickhouse.database` must differ as well.

#### When something is wrong

Look at the Pods first, then at the log of the one that is not well:

```bash
kubectl -n atlhyper get pods -o wide
kubectl -n atlhyper describe pod <pod>                           # why it does not start
kubectl -n atlhyper logs atlhyper-station-0 -c station           # reading Kubernetes, reporting to the Master
kubectl -n atlhyper logs atlhyper-station-0 -c collector         # receiving and storing telemetry
kubectl -n atlhyper logs atlhyper-station-0 -c clickhouse
kubectl -n atlhyper logs <agent-pod>                             # node metrics, container logs
kubectl -n atlhyper logs deployment/atlhyper-controller
```

| What you see | Where to look |
|--------------|---------------|
| The whole cluster is shown as offline | The Station: the log of `station`. If its Pod does not start at all, `describe` says why, for example that its volume cannot be attached |
| Resources are shown, but for traces, logs and metrics the page says that the data source (ClickHouse) is unreachable | ClickHouse in the Station. The status of the Pod is `Init:2/3` while ClickHouse starts, and `Init:CrashLoopBackOff` when it cannot, for example because its volume is full: see "A larger volume" under [Upgrade](#upgrade). With `Running` and `2/3` ready, look at the log of `collector` |
| The Pod of the Station stays in `Init:CrashLoopBackOff` and the log of `check-clickhouse-cpu` names AVX2 | The CPU of that node is too old for the ClickHouse image you set. The official images from 26.6 on need AVX2, which processors from before 2013 and many small ones (Celeron, Atom) do not have. The default, 24.8, runs without it; the newest long-term support version that does is 26.3: `--set station.clickhouse.image=docker.io/clickhouse/clickhouse-server:26.3`. There is no official image of newer versions for such machines, only a program to download. The rest of AtlHyper keeps working meanwhile |
| Traces, logs or metrics of an application are missing | The address the application sends to, then the log of `collector` in the Station |
| The metrics or container logs of one node are missing | The Agent on that node. `Pending` with "didn't have free ports" in `describe`: another Pod uses one of its ports (19133, 19888, 19317, 19318) on that node; choose others with `agent.ports`, as for a [second installation](#a-second-installation-in-the-same-cluster). Restarting again and again: its log |
| Applications send, but nothing arrives | The log of the Agent on the node of the application. A line with `agent.applications.route=station` and the address of the Pod: the Agent does not recognise the network of the cluster, see [above](#send-data-from-your-applications). Nothing in the log, and the application reports timeouts: there is no Agent on that node, or a network policy is in the way |
| Nodes have metrics, but not how much their Pods use | The log of `collector` in the Agents, lines with `kubeletstats`. The kubelet must accept service account tokens (the default) and listen on `agent.kubelet.port` |
| Data is missing for a while, or the freshness display says data was lost | ClickHouse could not store it, or the Station was restarted. Look at the log of `clickhouse` in the Station and at how full its volume is; see [Upgrade](#upgrade) |
| The use of a volume is not shown | A hostPath volume is a directory on the disk of a node. It has no size of its own, and Kubernetes does not report it; a local-path you installed yourself creates such volumes too. Watch the disk of the node instead. For the local-path that comes with k3s there is a figure, but it is the use of the whole disk, not of the one volume; AtlHyper counts it with that disk and does not list it separately |
| The SLO page is empty | The page Environment says which ingress was recognised and what is missing; see [Requests at the ingress](#requests-at-the-ingress) |

**The node of the Station has failed.** The Station has a volume that only one node can use at a time. When its node loses power or the network, Kubernetes cannot know whether the Station still runs there, so it does not start it anywhere else. Until the node is back or you step in, the cluster is shown as offline and no telemetry is received.

```bash
kubectl -n atlhyper get pod atlhyper-station-0 -o wide    # NODE is where it runs; after some minutes it stays in Terminating
kubectl get nodes                                         # that node is NotReady
```

If the node comes back, the Station continues by itself. If not, first make sure that the machine is switched off: a ClickHouse still running there could damage the data. Then tell Kubernetes that the node is out of service. It removes the Pods of that node, releases their volumes, and the Station starts on another node:

```bash
kubectl taint nodes <node> node.kubernetes.io/out-of-service=nodeshutdown:NoExecute
kubectl taint nodes <node> node.kubernetes.io/out-of-service-                          # later, when the node is repaired
```

This needs storage that other nodes can reach. A volume on the disk of the failed node stays there: repair the node, or delete the volume claim `atlhyper-station-data` and run the upgrade command again to start with an empty one.

#### Uninstall

```bash
helm uninstall atlhyper --namespace atlhyper
```

This keeps the database, the telemetry data and the keys: installing again under the same name continues where it stopped. To delete them too (with the volume left over from v3, if there is one):

```bash
kubectl -n atlhyper delete pvc,secret -l app.kubernetes.io/instance=atlhyper
```

If you collected container logs, the small directory `/var/lib/atlhyper-agent` stays on every node; delete it there. If the cluster has a second installation, delete only the part of this one, `/var/lib/atlhyper-agent/<namespace>_<release>`. If you turned on [disk health](#disk-health), do the same with `/var/lib/atlhyper-disks`.

### Prerequisites for running from source

- Go 1.26 (see `go.mod`)
- Node.js 24
- A Kubernetes cluster for the Station
- Optional: an OpenTelemetry Collector writing to ClickHouse. Without it the Station runs in Kubernetes-only mode (resources, events, changes and operations work; the pages for traces, logs, metrics and SLO say that telemetry is not installed).

### Quick start (development)

Run the commands from the repository root.

**1. Start the Master**
```bash
export MASTER_ADMIN_USERNAME=admin
export MASTER_ADMIN_PASSWORD=$(openssl rand -base64 16)
export MASTER_JWT_SECRET=$(openssl rand -base64 32)
export MASTER_ENCRYPTION_KEY=$(openssl rand -base64 48)

go run ./cmd/atlhyper_master
# API: :8080, Station endpoint: :8081
# SQLite file: data/master.db
```

**2. Start the web UI**, with every change visible at once. It forwards `/api` to the Master on this machine (port 8080, or `MASTER_GATEWAY_PORT`).
```bash
cd atlhyper_web
npm ci --legacy-peer-deps
npm run dev
# Open http://localhost:3000
```

**3. Register the cluster and start the Station**

Sign in as the admin, open **Settings → Clusters**, register a cluster ID and issue a token (it is shown only once). The Station refuses to start without a token.
```bash
export AGENT_MASTER_URL=http://localhost:8081
export AGENT_MASTER_TOKEN=<issued-token>
export AGENT_CLUSTER_ID=my-cluster          # must match the registered cluster ID
export AGENT_KUBECONFIG=$HOME/.kube/config  # omit when running inside the cluster
# Optional: export AGENT_CLICKHOUSE_ENDPOINT=clickhouse://localhost:9000

go run ./cmd/atlhyper_station
```

### One Master with the web UI built in

This is what the image contains. Without `-tags webui` the Master has no web UI and says so in the browser; its API works.

```bash
(cd atlhyper_web && npm ci --legacy-peer-deps && npm run build)
go build -tags webui -o atlhyper-controller ./cmd/atlhyper_master
```

### Web tests

```bash
cd atlhyper_web
npm test                                       # unit tests
npm run test:e2e:browser                       # once: the headless browser
npm run test:e2e                               # build a Master with the web UI, then open every page; the API is faked
```

### Container images

The Dockerfiles are in `deploy/docker/`. Build from the repository root:

```bash
docker build -f deploy/docker/Dockerfile.controller -t atlhyper-controller .   # Master, with the web UI
docker build -f deploy/docker/Dockerfile.station    -t atlhyper-station .
```

The Agent has no image of its own: it is a second program in the Station image (`atlhyper-agent`), so an upgrade replaces both with one image. The Collector of the Station is in that image too (`atlhyper-station collect`), in a container of its own: it is the one that needs memory, and when it fails the Station goes on reporting. It is built from the libraries of the official OpenTelemetry Collector and writes the same tables.

Only one Master replica can run at a time, also with your own MySQL or TiDB: the latest state of the clusters and the command queue are kept in its memory. With the default database the data is a single SQLite file, in the Master image `/app/data/master.db`: mount a persistent volume at `/app/data`, otherwise the data is lost when the container is replaced (the startup log says so).

The Master runs as user 10001 (group 10001) and must be able to write to that volume; earlier images ran as root, so volumes filled by them belong to root. On Kubernetes set `fsGroup: 10001` in the Pod's `securityContext`. Storage that ignores `fsGroup` (hostPath and similar) and Docker bind mounts need `chown -R 10001:10001 <directory>` on the machine that holds the data, with the Master stopped. When the Master cannot write its database, it does not start, and the error names the file, its owner and what to do. The Helm chart sets `fsGroup` itself.

### Configuration reference

Defaults not listed here (limits, retention periods, timeouts) are in `atlhyper_master/self/config/types.go` and `atlhyper_station/config/types.go`.

#### Master

| Variable | Required | Default | Description |
|----------|----------|---------|-------------|
| `MASTER_ADMIN_USERNAME` | Yes | - | Username of the first admin, created at start only while no admin can sign in. 3–32 lowercase letters, digits and `. _ -`, starting with a letter or digit; otherwise that start fails |
| `MASTER_ADMIN_PASSWORD` | Yes | - | Password of that admin, used only when the account is created. At least 12 characters and not a common password; otherwise that start fails. Once there is an admin, neither variable is used again: if you delete the first admin, it does not come back on the next start. See [Members and passwords](#members-and-passwords) |
| `MASTER_JWT_SECRET` | Yes | - | Signing key for web sessions; at least 32 bytes |
| `MASTER_ENCRYPTION_KEY` | Yes | - | Key for encrypting stored credentials (model API keys, notification settings); at least 32 bytes. The database keeps a check value encrypted with it: starting with a key that does not match the database fails. Keep the key together with database backups |
| `MASTER_ENCRYPTION_PREVIOUS_KEYS` | No | - | Comma-separated old keys, used only for decryption while rotating `MASTER_ENCRYPTION_KEY`; data is re-encrypted with the current key on startup. Keep the old key for a day after the change: links for setting a password that were given out before stop working when it is removed |
| `MASTER_ENCRYPTION_DISCARD_UNDECRYPTABLE` | No | - | Only for a lost encryption key; leave unset otherwise. See [Lost encryption key](#lost-encryption-key) |
| `MASTER_GATEWAY_PORT` | No | `8080` | Web/API port |
| `MASTER_AGENTSDK_PORT` | No | `8081` | Port the Stations connect to |
| `MASTER_DB_TYPE` | No | `sqlite` | `sqlite`, or `mysql` for your own MySQL or TiDB |
| `MASTER_DB_DSN` | With `mysql` | - | Address of the database, `user:password@tcp(host:3306)/name`. It contains the password: take it from a Secret |
| `MASTER_DB_PATH` | No | `data/master.db` | Only with `sqlite`. SQLite file, relative to the working directory (`/app/data/master.db` in the image). The incident journal `incident-journal.db` sits in the same directory |
| `MASTER_PUBLIC_URL` | No | - | Address users open AtlHyper at (e.g. `https://atlhyper.example.com`); used for incident links in notifications, in mails to members, for the redirect URI of [external sign-in](#sign-in-with-an-external-account) for the address of the [MCP endpoint](#connect-claude-mcp) and in the command for [machines outside the cluster](#machines-outside-the-cluster) |
| `MASTER_TIMEZONE` | No | `UTC` | IANA time zone used to display times in notifications; storage and APIs always use UTC |
| `MASTER_GATEWAY_CLIENT_IP_HEADER` | No | - | Header in which the outermost entry point (such as a CDN) writes the real client address. Empty means the TCP peer address is used. Do not use `X-Forwarded-For`; clients can forge it. When it is not set, wrong passwords lock only the account, not the address, and the per-address request limits below are shared by everybody who comes through the same proxy |
| `MASTER_GATEWAY_RATE_LIMIT_PER_MINUTE`, `MASTER_GATEWAY_LOGIN_RATE_LIMIT_PER_MINUTE`, `MASTER_GATEWAY_MAX_BODY_KB` | No | `3000`, `20`, see config | Request limits of the web API. The first two count per client address; an IPv6 /64 network counts as one address. Above the sign-in limit even a correct password is refused until the minute is over. Without `MASTER_GATEWAY_CLIENT_IP_HEADER`, all people behind the same proxy share these numbers: 20 sign-in attempts a minute for everybody together |
| `MASTER_SESSION_ACCESS_TTL`, `MASTER_SESSION_IDLE_TIMEOUT`, `MASTER_SESSION_MAX_LIFETIME` | No | see config | Web session lifetimes. The page renews the access token in the background with a refresh token in an `HttpOnly` cookie. Logging out or disabling an account ends its sessions immediately |
| `MASTER_OIDC_ISSUER` | No | - | Enables sign-in through an OpenID Connect provider, see [Sign in with an external account](#sign-in-with-an-external-account). When set, `MASTER_OIDC_CLIENT_ID`, `MASTER_OIDC_CLIENT_SECRET`, `MASTER_OIDC_COOKIE_SECRET` (at least 32 bytes) and `MASTER_PUBLIC_URL` are required |
| `MASTER_OIDC_PROVIDER_ID` | No | `sso` | Name of the provider in the redirect URI and behind the names of its accounts; lowercase letters, digits, `-` and `_` |
| `MASTER_OIDC_DISPLAY_NAME` | No | `SSO` | Name on the sign-in button |
| `MASTER_OIDC_IDENTITY_KEY` | No | the issuer | Issuer that external accounts are stored under. Only needed when the provider's issuer changes |
| `MASTER_OIDC_PROVIDERS` | No | - | Names of several providers, comma-separated. Each has its own `MASTER_OIDC_<NAME>_ISSUER`, `_CLIENT_ID`, `_CLIENT_SECRET` (all required), `_DISPLAY_NAME`, `_IDENTITY_KEY`, `_TRUSTED_DOMAINS` and `_REAUTH_DAYS`. Not together with the single-provider variables above |
| `MASTER_SMTP_HOST`, `MASTER_SMTP_PORT`, `MASTER_SMTP_USERNAME`, `MASTER_SMTP_PASSWORD`, `MASTER_SMTP_FROM` | No | - | Mail server for codes and notifications, instead of the one in **Settings → Notifications**, see [Members and passwords](#members-and-passwords). Set all five or none: when one is missing, empty or not valid, the Master does not start and names it. Mail is only sent encrypted: port `587` uses STARTTLS, any other port TLS from the start |
| `MASTER_AGENT_AUTH_MODE` | No | `enforce` | Check of the token a Station sends: `off` / `warn` / `enforce`. Any other value fails startup |
| `MASTER_BOOTSTRAP_CLUSTER_ID`, `MASTER_BOOTSTRAP_AGENT_TOKEN` | No | - | Register one cluster on first start, so its Station can connect without signing in first; used by the Helm chart. Set both or none. The token is `atlk_` followed by 43 or more letters, digits, `-` or `_`. Ignored once a cluster has been registered |
| `MASTER_AGENTSDK_MAX_SNAPSHOT_MB` | No | see config | Maximum size of one snapshot |
| `MASTER_MCP_ENABLED` | No | `false` | Opens the MCP endpoint (Streamable HTTP, read-only tools) at `<MASTER_PUBLIC_URL>/mcp`, on the port of the web UI, see [Connect Claude](#connect-claude-mcp). `MASTER_PUBLIC_URL` is then required and has to be an `https` address (`http` only for localhost) |
| `MASTER_MCP_TRUSTED_PROGRAMS` | No | - | Further programs people may connect, besides Claude: comma-separated `https` prefixes of the address of the program's client metadata document, e.g. `https://client.example.com/oauth/` |
| `MASTER_MCP_RATE_LIMIT_PER_MINUTE`, `MASTER_MCP_MAX_RESULT_CHARS` | No | see config | Limits of the MCP endpoint |
| `MASTER_AI_SEED_PROVIDER`, `MASTER_AI_SEED_NAME`, `MASTER_AI_SEED_MODEL`, `MASTER_AI_SEED_API_KEY`, `MASTER_AI_SEED_BASE_URL` | No | - | Create one model provider on first start when none exists (`gemini` / `openai` / `anthropic` / `ollama` / `bedrock` / `openai-compatible`; `ollama` and `openai-compatible` need `MASTER_AI_SEED_BASE_URL`). Roles are still assigned in **Settings → AI** |
| `MASTER_AI_MAX_AUTO_INVESTIGATIONS` | No | `3` | How many automatic deep investigations may run at the same time; the rest wait in a queue. Investigations started by a person never wait and do not count |
| `MASTER_AI_BEDROCK_REGION` | No | see config | AWS region for Bedrock providers |
| `MASTER_AI_GITHUB_PRIVATE_REPOS` | No | - | Private repositories (`owner/repo`, comma-separated) the AI's GitHub tools may read; empty means public repositories only. Do not list repositories that hold credentials |
| `GITHUB_APP_ID`, `GITHUB_APP_SLUG`, `GITHUB_PRIVATE_KEY_PATH` | No | - | GitHub App used for the GitHub connection. In the app's own settings on GitHub, set the callback to `<web-address>/auth/github/callback`; there is nothing to set here for it |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | No | - | OTLP endpoint for AtlHyper's own traces, runtime metrics and logs. When unset, AtlHyper itself does not appear under AI apps or in a service's runtime tab |
| `MASTER_PPROF_PORT` | No | `0` | Port that serves only `/debug/pprof/`, so the Station can profile the Master; `0` disables it |
| `MASTER_LOG_LEVEL`, `MASTER_LOG_FORMAT` | No | `info`, `text` | Log level and format (`text` / `json`) |

#### Station

| Variable | Required | Default | Description |
|----------|----------|---------|-------------|
| `AGENT_MASTER_URL` | No | `http://localhost:8081` | Address of the Master, with the port for Stations (`MASTER_AGENTSDK_PORT`) |
| `AGENT_MASTER_TOKEN` | Yes | - | Cluster token issued in **Settings → Clusters**. Sent as `Authorization: Bearer` on every request. Treat it as a credential |
| `AGENT_CLUSTER_ID` | No | kube-system UID | Cluster ID; must match the registered one |
| `AGENT_KUBECONFIG` | No | - | kubeconfig path; falls back to `KUBECONFIG`, then to in-cluster configuration |
| `AGENT_CLICKHOUSE_ENDPOINT` | No | - | ClickHouse address (e.g. `clickhouse://localhost:9000`); empty means Kubernetes-only mode |
| `AGENT_CLICKHOUSE_DATABASE` | No | `atlhyper` | ClickHouse database |
| `AGENT_CLICKHOUSE_QUERY_MEMORY_MIB` | No | `4096` | The most memory one query may use in ClickHouse, at most 4096. The chart sets half of the memory limit of ClickHouse |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | No | - | Where the Station sends external probe results. When unset, probes still run but SLO has no external view |
| `AGENT_PROBE_INTERVAL`, `AGENT_PROBE_TIMEOUT`, `AGENT_PROBE_CONFIG_INTERVAL` | No | see config | External probe timing; each domain's own interval is set in the web UI |
| `AGENT_HEALTH_ADDR` | No | `:8082` | Health check address |
| `AGENT_LOG_LEVEL`, `AGENT_LOG_FORMAT` | No | `info`, `text` | Log level and format |

### Members and passwords

**One list decides who gets in.** **Settings → Members** has one row per person: an email address and a level. Whoever is not on it cannot get in, whichever way they try. Add people by their addresses, several at once, with a level from 1 to 3. AtlHyper does not tell them, so let them know yourself. The first time, they sign in with an [external account](#sign-in-with-an-external-account) that has this address, or set a password. From then on, the address works with that one way of signing in only.

**Everyone sets their own password.** The first password and a forgotten one are the same thing: **First time here, or forgot your password** on the sign-in page sends a 6-digit code to the address. With the code, which works once and for 10 minutes, the person sets a password and is signed in. The page says the same whether or not the address is on the list. A password has at least 12 characters, and very common ones are refused. A new password ends all sessions the person had before and disconnects their external programs. Under **My account**, people change it with a code to their own address, and then sign in again in this browser too. Administrators cannot see, set or change anybody's password.

**Codes need a mail server.** They go out through the one in **Settings → Notifications**, the same that sends notifications; that page also shows whether the latest of these mails were sent. Only administrators can change it, and AtlHyper asks for their own sign-in again first: whoever controls it can receive the codes of others. At most 60 of each kind are sent in an hour. For somebody who has not registered yet and gets no code, or whose codes keep being refused, an administrator can get a link to set the first password instead, from the ⋯ menu of that row in **Settings → Members**. While no mail server is set up, this is the only way, and the sign-in page does not offer codes. The link is shown once and works once, for 24 hours; whoever has it can sign in as that person, so the administrator has to sign in again here too. Without a mail server, a password under **My account** is changed with the current one. If it is forgotten, an administrator chooses **Have them register again** for that person and gives them such a link; for an administrator there is only the command below. An account without an email address, such as the first admin, always works this way. It can add an address under **My account**, or an administrator enters one for it.

**The mail server can also come from the deployment**, so that its account stays with your other secrets. With the Helm chart, put the username and the password into a Secret of your own and the rest into your values:

```bash
kubectl -n atlhyper create secret generic atlhyper-smtp \
  --from-literal=username='<username>' --from-literal=password='<password>'
```

```yaml
master:
  extraEnv:
    - { name: MASTER_SMTP_HOST, value: smtp.example.com }
    - { name: MASTER_SMTP_PORT, value: "587" }
    - { name: MASTER_SMTP_FROM, value: noreply@example.com }
    - name: MASTER_SMTP_USERNAME
      valueFrom: { secretKeyRef: { name: atlhyper-smtp, key: username } }
    - name: MASTER_SMTP_PASSWORD
      valueFrom: { secretKeyRef: { name: atlhyper-smtp, key: password } }
```

It then takes the place of the one in **Settings → Notifications**. That page still shows the server, the port, the sender and the latest mails, but not the username, and nobody can change it there. A server entered there before is kept, and used again when the variables are gone. `MASTER_SMTP_FROM` has to be an address that this account may send from. The Master reads all of this only when it starts, so restart it after changing the Secret.

**Somebody has a new address.** The address is part of the list, so an administrator changes it there, not the person. The person is signed out everywhere, the old password or external account no longer works, and they register once more with the new address; the account, its level and its history stay. The old address is told by mail. An administrator's address cannot be changed by others: lower the level first.

**One administrator always stays.** The last administrator who can sign in cannot be deleted, disabled or lowered. One who has not registered yet does not count, nor does one whose external account does not get in any more, because its address changed there or the provider was removed here. **Settings → Members** shows both. When the only administrators left use external accounts, **Settings → Members** says so: keep one with a password in case the provider stops working.

**Sign out elsewhere.** **My account** has a button that ends every session except the one in this browser and disconnects your external programs. It is there for external accounts too.

**No code arrives, or no administrator can sign in.** Whoever may run `kubectl exec` in the namespace gets a link to set a password with this command, while the Master is running. It takes a username, an email address or, for an account that has neither, the number shown in **Settings → Members**, such as `'#12'`:

```bash
kubectl -n atlhyper exec deployment/atlhyper-controller -- ./atlhyper-controller reset-password admin
```

The old password stops working and the sessions of that account end at once. When the only administrator uses an external account and cannot get in with it any more, add `--switch-to-password`: that account then has a password, and the external account no longer works for it. Changing `MASTER_ADMIN_PASSWORD` does nothing here: it is used only when the account is created.

**Locked after wrong passwords.** Several wrong passwords in a row lock the account for a while, up to about an hour. Whoever is signed in stays signed in, and a browser that signed in to the account before can still do so. An administrator can unlock it in **Settings → Members**. Addresses from which many wrong passwords come are locked as well, but only if the Master knows the real address: set `MASTER_GATEWAY_CLIENT_IP_HEADER` when there is a proxy or CDN in front of it.

### Sign in with an external account

Instead of setting a password, members can sign in with Google or with any other OpenID Connect provider. The example uses Google.

**1. Register AtlHyper at the provider.** In the Google Cloud console, open **Google Auth Platform → Clients** and create a client of the type **Web application** with one authorized redirect URI:

```text
https://atlhyper.example.com/api/v2/auth/federation/google/callback
```

It is `<MASTER_PUBLIC_URL>/api/v2/auth/federation/<MASTER_OIDC_PROVIDER_ID>/callback` and has to match to the letter; the Master writes it to its log when it starts. Copy the client ID and the client secret.

**2. Configure the Master.** With the Helm chart, put the two secrets into a Secret of your own and the rest into your values:

```bash
kubectl -n atlhyper create secret generic atlhyper-oidc \
  --from-literal=client-secret='<client-secret>' --from-literal=cookie-secret="$(openssl rand -hex 32)"
```

```yaml
master:
  publicURL: https://atlhyper.example.com
  extraEnv:
    - { name: MASTER_OIDC_ISSUER, value: "https://accounts.google.com" }
    - { name: MASTER_OIDC_PROVIDER_ID, value: google }
    - { name: MASTER_OIDC_DISPLAY_NAME, value: Google }
    - { name: MASTER_OIDC_CLIENT_ID, value: "<client-id>" }
    - name: MASTER_OIDC_CLIENT_SECRET
      valueFrom: { secretKeyRef: { name: atlhyper-oidc, key: client-secret } }
    - name: MASTER_OIDC_COOKIE_SECRET
      valueFrom: { secretKeyRef: { name: atlhyper-oidc, key: cookie-secret } }
```

The issuer has to be exactly the one in the provider's discovery document, including a slash at the end if there is one. Other providers work the same way with their own issuer; choose a short provider ID, because it is part of the redirect URI.

**Who can sign in.** Only people on the [list of members](#members-and-passwords): the address that the provider gives has to be on it, and the provider has to say it is verified. With the first sign-in, the person gets in right away, at the level on the list. Somebody who is not on the list is told so; add the address and have them sign in again. When the address was registered before with a password or with another provider, the page says which one to use.

**The address is checked at every sign-in.** When a person's address at the provider has changed, all their sessions end and their external programs are disconnected. Once the new address is on the list too, their next sign-in leads back to the same account, at the level of the new row.

**Names.** The name of an external account is whatever the person entered at the provider, so the audit log and the pages always add the provider, as in `Alice (google)`.

**If an external account may be in the wrong hands**, **Sign them out** next to the person in **Settings → Members** ends all their sessions and disconnects their external programs. They can still sign in again, so have them change the password at the provider first, or disable the account.

**When the provider cannot be reached**, only this way of signing in is affected: its button says so and works again by itself.

**When the provider's issuer changes** but its users stay the same, set `MASTER_OIDC_IDENTITY_KEY` to the old issuer, so that existing accounts are still recognized. Otherwise leave it unset, and do not change it later.

**More than one provider.** List their names in `MASTER_OIDC_PROVIDERS` and give each of them its own group of variables, `MASTER_OIDC_<NAME>_…`; `<NAME>` is the name in capital letters, with `_` for `-`. `MASTER_OIDC_COOKIE_SECRET` stays one for all, and the client secrets (`MASTER_OIDC_GOOGLE_CLIENT_SECRET` and so on) come from your Secret as before:

```yaml
    - { name: MASTER_OIDC_PROVIDERS, value: "google,microsoft" }
    - { name: MASTER_OIDC_GOOGLE_ISSUER, value: "https://accounts.google.com" }
    - { name: MASTER_OIDC_GOOGLE_DISPLAY_NAME, value: Google }
    - { name: MASTER_OIDC_GOOGLE_CLIENT_ID, value: "<client-id>" }
    - { name: MASTER_OIDC_MICROSOFT_ISSUER, value: "https://login.microsoftonline.com/<tenant-id>/v2.0" }
    - { name: MASTER_OIDC_MICROSOFT_DISPLAY_NAME, value: Microsoft }
    - { name: MASTER_OIDC_MICROSOFT_CLIENT_ID, value: "<client-id>" }
    - { name: MASTER_OIDC_MICROSOFT_TRUSTED_DOMAINS, value: "example.com" }
    - { name: MASTER_OIDC_MICROSOFT_REAUTH_DAYS, value: "7" }
```

Each provider has its own button and its own redirect URI (its name takes the place of `google` above), and one that cannot be reached does not affect the others. An address works with one provider only: somebody who registered with one cannot sign in with another that has the same address. You can change from the single-provider variables at any time: with the same name and issuer, people keep their accounts. The two ways cannot be mixed. A mistake here, such as a provider that is not on the list, stops the Master from starting, and the message names the variable. When you rename a provider or take it off the list, everybody who signed in with it has to sign in again.

**Trust the addresses of a domain.** Some company identity systems do not say whether an email address is verified. `MASTER_OIDC_<NAME>_TRUSTED_DOMAINS` lists the domains (without their subdomains) whose addresses count as verified when they come from this provider. List only domains whose addresses are handed out by whoever runs the provider. They count even if the provider says one is not verified, because AtlHyper cannot tell that from saying nothing. When the list is empty, only addresses the provider calls verified count.

**Go back to the provider every few days.** AtlHyper is not told when a company disables somebody's account. With `MASTER_OIDC_<NAME>_REAUTH_DAYS` set to `7`, people who signed in with this provider have to do so again after 7 days, and then return to the page they were on; whoever was disabled there no longer gets in. The external programs they connected stop as well, at most an hour later. A program that has already given up has to be connected again. `0`, the default, asks for nothing. A smaller number applies to existing sign-ins too.

**Microsoft 365 (Entra ID).** It works as a standard OpenID Connect provider, but has not been tried against a real tenant yet. Four things to know:

- The issuer contains the ID of your tenant, as above. `common` and `organizations` do not work.
- Microsoft does not say whether an address is verified, so list your company's domains in `MASTER_OIDC_MICROSOFT_TRUSTED_DOMAINS`. Guests with an address elsewhere are then not trusted.
- Keep the app registration. Microsoft gives every person a different ID for each registration, so with another one everybody comes back as a new person. Renew the client secret in the same registration when it expires.
- Set `MASTER_OIDC_MICROSOFT_REAUTH_DAYS` to `7`, so that people who leave the company lose access within a week.

### Connect Claude (MCP)

The MCP endpoint lets Claude look things up in AtlHyper. It can only read. It is off by default. To open it, set the address people use and one variable:

```yaml
master:
  publicURL: https://atlhyper.example.com
  extraEnv:
    - { name: MASTER_MCP_ENABLED, value: "true" }
```

The endpoint is `https://atlhyper.example.com/mcp`, on the same port and host name as the web UI. Whatever stands in front of the Master has to pass the whole host name on, including `/mcp`, `/oauth/` and `/.well-known/`; the Ingress and the HTTPRoute of the chart do. Claude on the web, desktop and mobile connects from Anthropic's servers, so the address has to be reachable from the internet over HTTPS. Claude Code connects from your own computer.

**Connect.** **My account** (in the menu with your name) shows the address and the steps:

- Claude on the web, desktop and mobile: **Settings → Connectors → Add custom connector**, paste the address, then **Connect**.
- Claude Code: `claude mcp add --transport http atlhyper https://atlhyper.example.com/mcp`, then `/mcp` in Claude Code.

You sign in to AtlHyper, with a local or an external account, and a page shows which program is asking, which account is in use and what the program will see. AtlHyper asks every time a program connects. Allow it only if you started the connection yourself just now: a link to that page that somebody sends you would connect their program to your account.

**What it can see** follows the current level of the person, checked on every call. A program can never change anything, and never sees what is in Secrets and ConfigMaps.

**Disconnect** a program under **My account**; it is refused on its next call. All programs of a person are disconnected when a new password is set, when an administrator changes their address, when they sign out elsewhere or an administrator signs them out, and when the account is disabled or deleted. Signing out in one browser does not disconnect them. A connection also ends after 90 days, or after 30 days without use.

**Other programs** can connect when they identify themselves with a client metadata document (an `https` address) and that address is under a prefix in `MASTER_MCP_TRUSTED_PROGRAMS`.

**Without a person**, for example a chatbot, use a service account: create it in **Settings → Members** and send its token as `Authorization: Bearer <token>`.

### Lost encryption key

When `MASTER_ENCRYPTION_KEY` does not match the database, the Master refuses to start and its error says why. First make sure the key is really gone: when rotating, put the old key in `MASTER_ENCRYPTION_PREVIOUS_KEYS`; when restoring a backup, use the key from the time of that backup.

If the key cannot be recovered, the same error gives a fingerprint for this mismatch. Set `MASTER_ENCRYPTION_DISCARD_UNDECRYPTABLE=<fingerprint>` and start again. The Master then:

- empties every stored credential that no configured key can decrypt: model API keys, the outgoing mail settings and notification receivers' settings (receivers keep their name, type and on/off state). Fill them in again in Settings;
- re-encrypts the check value with the current key, and logs how many entries it emptied in each store (never their contents).

Credentials that a configured key can still decrypt are kept. Other data (users and their passwords, incidents, audit, other settings) is not touched; links for setting a password that were given out before stop working. The fingerprint is valid only for that one mismatch: once the Master is up, remove the variable. Left set, it does nothing (the Master logs a reminder), and a later mismatch has a different fingerprint, so it is never emptied by accident. Without the variable, or with a different value, a mismatch still stops the Master and nothing is changed.

---

## Project Structure

```
atlhyper/
├── atlhyper_master/        # Master
│   ├── api/                #   HTTP API, sign-in, permission table; query and operation entry points; the web pages
│   ├── intake/             #   Station endpoint (snapshots, commands, heartbeats), snapshot processing, in-memory store, command queue
│   ├── detect/             #   AIOps engine (graph, baseline, risk, state machine, incidents), error groups, probes, gaps in the data
│   ├── investigate/        #   Model adapters, tools, investigation, chat, MCP endpoint
│   ├── resolve/            #   Change plans (approval, execution, watching, revert), incident flow, postmortem
│   ├── notify/             #   Notification pipeline and channels
│   ├── auth/               #   Sessions, external sign-in, tokens
│   ├── changes/            #   What changed, comparison of releases
│   ├── code/               #   Code hosting (GitHub), locating the code behind an error
│   ├── services/           #   Service identity, entry paths, call graph, runtime, profiles, AI calls
│   ├── middleware/         #   Databases and caches: health, troubles, users, access
│   ├── machines/           #   Machines outside the cluster
│   ├── capacity/           #   Capacity
│   ├── onboard/            #   Onboarding and conformance checks
│   ├── store/              #   SQLite storage and migrations, backup
│   ├── self/               #   Configuration, the Master’s own telemetry and profiles
│   ├── commands/           #   Command line (accounts, backup)
│   └── shared/             #   Types, codes and functions every group may use
│
├── atlhyper_station/       # Station: reads Kubernetes, queries, runs commands; its Collector is built in
│   ├── sdk/                #   Kubernetes and ClickHouse clients
│   ├── repository/         #   Kubernetes resources and ClickHouse queries
│   ├── service/            #   Snapshots, commands, external probes
│   ├── concentrator/       #   Time-series aggregation
│   ├── scheduler/          #   Snapshot, command and heartbeat loops
│   ├── gateway/            #   Communication with the Master
│   └── collector/          #   The OpenTelemetry Collector built into it
│
├── atlhyper_web/           # Web UI (Next.js)
│   └── src/
│       ├── app/            #   Pages
│       ├── ui/             #   Components by page area
│       ├── queries/        #   Data fetching
│       ├── api/            #   API client
│       └── i18n/           #   Chinese, Japanese and English
│
├── api/                    # OpenAPI spec (openapi.yaml); web types are generated from it
├── model/                  # Models shared by Master and Station
├── common/                 # Shared packages (logger, crypto, gzip, ...)
├── cmd/                    # Entry points
├── deploy/docker/          # Dockerfiles
├── deploy/helm/            # Helm chart and its tests
├── tools/                  # Developer tools
└── docs/                   # Screenshots and translations
```

---

## AIOps Engine

The engine runs on every snapshot. Its design rule is that every score can be explained: each risk value traces back to the inputs and rules that produced it, with no black-box model.

### Dependency graph

Built from each snapshot:

```
Ingress / entry ──routes_to──▶ Service ──selects──▶ Pod ──runs_on──▶ Node
                                 │
                                 └──calls──▶ Service (from traces)
```

Services that only appear in traces or logs are part of the graph too. Jobs and CronJobs are included as places where failures are recorded.

### Baseline and signals

- **Statistical** — Each entity's metrics (node usage and pressure, Pod restarts and readiness, service request rate, error rate and latency from traces, ingress error rate and latency, log counts) are compared with an exponential moving average and its spread, learned per entity.
- **Worse than usual and staying that way** — A service's error rate, P95 latency, error logs or request volume, compared with the same time over the last 7 days and with the hours before it changed. Each endpoint is also compared with its own usual P95, so a slow endpoint with only a few percent of the requests is found even when the service as a whole looks fine.
- **Deterministic** — Clear failures need no baseline: OOMKilled, CrashLoopBackOff, image pull and configuration errors, repeated container crashes, unavailable Deployments, failed Jobs, important Kubernetes events, sudden spikes of error logs.

### Risk scoring

Three stages: local risk from the signals of one entity, a time weight so that new problems count, and propagation along the dependency graph so that an entity's risk reflects what it depends on.

### State machine and incidents

```
Healthy ──▶ Warning ──▶ Incident ──▶ Recovery ──▶ Stable
               ▲                         │
               └──── problem returns ────┘
```

A state change needs the risk to stay above or below its threshold for a while, so short spikes do not open incidents. Incidents are stored in SQLite with their members, timeline, owners, evidence, investigation results, plans and postmortem.

---

## Security

### Permission levels

The server is the only source of permissions. Every API declares the permission it needs, and fields a caller may not see are removed on the server.

| Level | Who | Can see and do |
|-------|-----|----------------|
| 0 | Visitors who are not signed in, and members an administrator lowered to it | Cluster state and shape: resources, events, metrics, hardware, SLO, service aggregates, AIOps, log counts |
| 1 Viewer | Raised by an administrator | Plus content: the log entries of applications, traces, environment variable values, command history, profiles, code changes, which programs run on a node or machine, the Ask page |
| 2 Operator | Raised by an administrator | Plus changes and content that may hold credentials: which Secrets exist and their keys, ConfigMap contents, container logs, cluster operations, approving plans, starting investigations, incident handling and postmortems, notifications (the mail server only to look at), SLO targets, audit log, AI settings (read), recorded LLM prompts |
| 3 Admin | Raised by an administrator | Plus the contents of Secrets, and system settings: members and roles, the mail server, AI settings, GitHub, cluster registry |

Visitors who are not signed in have level 0. If that data should not be visible, limit access to the web address at the network level.

### Other measures

- **Sign-in** — Local accounts (passwords are stored only as hashes: argon2id, or bcrypt for an account from an earlier version until its next sign-in) or an OpenID Connect provider. Only addresses on the list of members get in, and only after the person has shown that the address is theirs: with a code sent to it, or because the provider has verified it (or its domain is one you trust for that provider). An address works with one way of signing in. Asking for a code gives the same answer for every address. Codes are stored only as hashes and stop working after 5 wrong tries. The role and account status are read from the database on every request, not trusted from the token. Login attempts are rate-limited; every attempt that is let through is audited, those refused by the limit are not. Giving out a link that sets somebody's first password, changing somebody's email address, making somebody an Admin (also when adding them), enabling a disabled Admin again and issuing a service account token ask for the administrator's own sign-in again.
- **Secrets** — Secret values are read through the Station only when an Admin asks for them, and each read is written to the audit log. No level can see AtlHyper’s own credentials, or change the image or replica count of AtlHyper’s own workloads from the web UI.
- **Audit** — Logins, operations, plan approvals, setting changes and reads of sensitive content are audited. When somebody who is not signed in keeps trying to change things, the first refusals of each minute are recorded one by one and the rest as one entry with their number.
- **Stored credentials** — Model API keys and notification credentials are encrypted in the database with `MASTER_ENCRYPTION_KEY`. Cluster tokens and service-account tokens are stored only as hashes and shown once when issued.
- **AtlHyper's own telemetry** — When `OTEL_EXPORTER_OTLP_ENDPOINT` is set, AtlHyper's own request spans carry no client address or user agent, and its exported logs carry user IDs only: no usernames, roles, client addresses, or raw Station errors. The Master's standard output still has them for whoever can read its container logs; the audit log keeps who did what from where.
- **Stations** — Every request of a Station carries its cluster's token; requests without a valid token are rejected by default.
- **External programs** — A program connected through MCP can only read, and sees what the person who allowed it can see at that moment. Its tokens are issued by the Master, stored only as hashes and checked in the database on every call, so disconnecting, disabling the account or lowering its level takes effect on the next call. Allowing, denying and disconnecting are audited, and so is every tool call, with the program it came from.
- **AI output** — Text sent to external models and MCP clients has credential-like strings replaced before it leaves. Prompts and responses recorded from other services are visible only to Operators and above, and each view is audited.
- **Code** — No credentials are hardcoded; every credential comes from environment variables or the encrypted settings.

---

## License

MIT

---

## Links

- [GitHub Repository](https://github.com/bukahou/atlhyper)
