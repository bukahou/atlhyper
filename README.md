# AtlHyper

**Next-Generation Kubernetes SRE Platform for the AI Era**

English | [中文](docs/static/readme/README_zh.md) | [日本語](docs/static/readme/README_ja.md)

---

AtlHyper is a next-generation SRE platform for the AI era, adopting a Master-Agent architecture to manage multi-cluster Kubernetes environments. It provides full-stack observability across four signal domains (Metrics / APM / Logs / SLO), an algorithm-driven AIOps engine, and AI-assisted operations, with the goal of building a "system runtime cognitive model" that lets systems understand themselves.

---

## Features

- **Multi-Cluster Management** — Manage multiple Kubernetes clusters from a single dashboard with automatic Agent registration
- **Real-Time Monitoring** — Live status and metrics visualization for 21 K8s resource types including Pod, Node, Deployment, etc.
- **Four-Signal Observability** — Full-stack Metrics / APM / Logs / SLO observability based on ClickHouse + OTel Collector
- **Distributed Tracing (APM)** — Trace waterfall, Span details, service topology, latency distribution, database call analysis
- **Log Query** — Multi-dimensional filtering (service/level/source class), timeline histogram, structured log details, Trace correlation
- **SLO Monitoring** — Dual-layer SLO tracking for Ingress (Traefik) + service mesh (Linkerd): latency distribution, error budget, status code distribution
- **AIOps Engine** — Dependency graph construction, EMA dynamic baseline, 3-stage risk scoring, state machine, incident lifecycle management
- **Causal Topology Graph** — Four-layer directed acyclic graph (Ingress -> Service -> Pod -> Node) with risk propagation visualization
- **AI Assistant** — Multi-model natural language operations (Chat + Tool Use), supports Gemini / OpenAI / Claude / Ollama / AWS Bedrock (local), incident summary and root cause analysis
- **AI Multi-Role Routing** — Three AI roles (background / chat / analysis) with per-role provider routing and daily token/call budget controls
- **AI Incident Analysis** — Automatic background analysis on incident creation, deep investigation with multi-round Tool Calling (up to 8 rounds), structured reports with confidence scoring
- **Alert Notifications** — Email (SMTP) and Slack (Webhook) integrations
- **Remote Operations** — Execute kubectl commands, restart Pods, scale deployments, cordon/uncordon Nodes remotely
- **Audit Logging** — Complete operation history with user tracking
- **Multi-Language** — Chinese, Japanese

---

## Tech Stack

| Component | Technology | Description |
|-----------|------------|-------------|
| **Master** | Go 1.24 + net/http + SQLite | Central control, data aggregation, API server, AIOps engine |
| **Agent** | Go 1.24 + client-go + ClickHouse | Cluster data collection, OTel data query, command execution |
| **Web** | Next.js 16 + React 19 + Tailwind CSS 4 + ECharts + G6 | Visual management interface |
| **Observability** | ClickHouse + OTel Collector + Linkerd | Time-series storage, telemetry collection, service mesh |
| **AI** | Gemini / OpenAI / Claude / Ollama / AWS Bedrock (Chat + Tool Use) | AI conversational operations, multi-role routing, incident analysis |

---

## Architecture

```
┌──────────────────────────────────────────────────────────────────────────────────┐
│                              AtlHyper Platform                                    │
├──────────────────────────────────────────────────────────────────────────────────┤
│                                                                                  │
│  ┌──────────┐    ┌──────────────────────────────────────────────────────────┐    │
│  │  Web UI  │───▶│                        Master                           │    │
│  │(Next.js) │◀───│                                                          │    │
│  └──────────┘    │  ┌─────────┐ ┌────────┐ ┌─────────┐ ┌────────────────┐  │    │
│                  │  │ Gateway │ │DataHub │ │ Service │ │   Database     │  │    │
│                  │  │  (API)  │ │(Memory)│ │(Business│ │   (SQLite)     │  │    │
│                  │  └─────────┘ └────────┘ │ Logic)  │ └────────────────┘  │    │
│                  │  ┌──────────────────┐   └─────────┘                     │    │
│                  │  │  AIOps Engine    │   ┌──────────────────────────┐     │    │
│                  │  │ Graph│Baseline│  │   │    AI (Multi-LLM+Role)  │     │    │
│                  │  │ Risk │State   │  │   │ Gemini│OpenAI│Claude   │     │    │
│                  │  │ Machine│Store  │  │   │ Ollama│Role Routing    │     │    │
│                  │  │        │       │  │   └──────────────────────────┘     │    │
│                  │  └──────────────────┘                                    │    │
│                  └──────────────────────────────────────────────────────────┘    │
│                                          │                                       │
│         ┌────────────────────────────────┼────────────────────────────────┐      │
│         │                                │                                │      │
│         ▼                                ▼                                ▼      │
│  ┌──────────────────┐         ┌──────────────────┐         ┌──────────────────┐  │
│  │  Agent (Cluster A)│        │  Agent (Cluster B)│        │  Agent (Cluster N)│ │
│  │                  │         │                  │         │                  │  │
│  │ SDK (K8s+CH)     │         │ SDK (K8s+CH)     │         │ SDK (K8s+CH)     │  │
│  │ Repository       │         │ Repository       │         │ Repository       │  │
│  │ Concentrator     │         │ Concentrator     │         │ Concentrator     │  │
│  │ Service          │         │ Service          │         │ Service          │  │
│  │ Scheduler        │         │ Scheduler        │         │ Scheduler        │  │
│  └────────┬─────────┘         └────────┬─────────┘         └────────┬─────────┘  │
│           │                            │                            │            │
│           ▼                            ▼                            ▼            │
│  ┌──────────────────┐         ┌──────────────────┐         ┌──────────────────┐  │
│  │ Kubernetes Cluster│        │ Kubernetes Cluster│        │ Kubernetes Cluster│ │
│  │                  │         │                  │         │                  │  │
│  │ ┌──────────────┐ │         │ ┌──────────────┐ │         │ ┌──────────────┐ │  │
│  │ │OTel Collector│ │         │ │OTel Collector│ │         │ │OTel Collector│ │  │
│  │ │node_exporter │ │         │ │node_exporter │ │         │ │node_exporter │ │  │
│  │ │   Linkerd    │ │         │ │   Linkerd    │ │         │ │   Linkerd    │ │  │
│  │ │  ClickHouse  │ │         │ │  ClickHouse  │ │         │ │  ClickHouse  │ │  │
│  │ └──────────────┘ │         │ └──────────────┘ │         │ └──────────────┘ │  │
│  └──────────────────┘         └──────────────────┘         └──────────────────┘  │
└──────────────────────────────────────────────────────────────────────────────────┘
```

---

## Screenshots

### Cluster Overview
Cluster health status, workload summary, SLO overview, node resource usage, recent alerts.

![Cluster Overview](docs/static/img/overview.png)

### Pod Management
Cross-namespace Pod list with filtering. Side drawer displays Pod details (basic info, containers, volume mounts, networking, scheduling).

![Pod Management](docs/static/img/cluster-pod.png)

### Node Management
Node list with detail drawer showing system info, roles, Pod CIDR, container runtime version. Supports cordon/uncordon operations.

![Node Management](docs/static/img/cluster-node.png)

### Node Metrics
Cluster-wide node-level hardware metrics: CPU, memory, disk, temperature. Supports multiple time ranges (1h/6h/1d/7d) and granularities (1m/5m/15m).

![Node Metrics](docs/static/img/observe-metrics.png)

### APM Distributed Tracing
Distributed trace analysis: latency distribution histogram, trace waterfall, Span details (with database attributes and K8s context). Supports Trace-Log correlation.

![APM Distributed Tracing](docs/static/img/observe-apm.png)

### Log Query
Multi-dimensional log filtering (service/level/source class), timeline histogram, structured log details (with Trace ID and K8s resource info). Supports full-text search.

![Log Query](docs/static/img/observe-logs.png)

### SLO Monitoring
Domain-level SLO overview (availability, P95 latency, error rate, error budget), latency distribution histogram, request method distribution, status code distribution.

![SLO Monitoring](docs/static/img/observe-slo.png)

### AIOps Risk Dashboard
Cluster risk score (0-100), high-risk entity list showing local risk / final risk / risk level and first anomaly time.

![AIOps Risk](docs/static/img/aiops-risk.png)

### AIOps Causal Topology
Four-layer dependency graph (Node -> Pod -> Service -> Ingress) with risk propagation visualization. Node detail panel shows baseline metrics and causal chains.

![AIOps Topology](docs/static/img/aiops-topology.png)

### AI Assistant
Multi-model natural language operations chat (supports Gemini / OpenAI / Claude / Ollama / AWS Bedrock) with Tool Use (incident query, analysis). Three AI roles (background / chat / analysis) with per-role provider routing and budget controls. Automatically outputs structured incident summaries and root cause analysis.

![AI Assistant](docs/static/img/aiops-chat.png)

---

## Data Flow

### Agent -> Master (Snapshot Reporting + Command Execution)

```
[Snapshot Stream]
K8s SDK ──▶ Repository ──▶ SnapshotService ──▶ Scheduler ──▶ Master
• K8s Resources: Pod, Node, Deployment, Service, Ingress, and 21 resource types total
• OTel Data: ClickHouse queries across Metrics / APM / Logs / SLO signal domains
• Time-Series Aggregation: Concentrator ring buffer (1 hour x 1 minute granularity)

[Command Stream]
Master ──▶ Agent Poll ──▶ CommandService ──▶ K8s SDK ──▶ Result → Master

[Heartbeat Stream]
Agent ──▶ Periodic Heartbeat ──▶ Master (connection state maintenance)
```

### Observability Pipeline (OTel -> ClickHouse -> Agent)

```
[Node Metrics]  node_exporter ──▶ OTel Collector ──▶ ClickHouse
[Ingress]       Traefik ──▶ OTel Collector ──▶ ClickHouse
[Mesh]          Linkerd Proxy ──▶ OTel Collector ──▶ ClickHouse
[Traces]        App SDK ──▶ OTel Collector ──▶ ClickHouse
[Logs]          App Logs ──▶ Filebeat ──▶ OTel Collector ──▶ ClickHouse

                    ClickHouse ◀── Agent periodic queries
```

---

## Deployment

### Prerequisites

- Go 1.24+
- Node.js 20+
- Kubernetes cluster(s) for Agent deployment
- ClickHouse (observability data storage)

### Quick Start (Development)

**1. Start Master**
```bash
export MASTER_ADMIN_USERNAME=admin
export MASTER_ADMIN_PASSWORD=$(openssl rand -base64 16)
export MASTER_JWT_SECRET=$(openssl rand -base64 32)
export MASTER_ENCRYPTION_KEY=$(openssl rand -base64 48)

cd cmd/atlhyper_master_v2
go run main.go
# Gateway: :8080, AgentSDK: :8081
```

**2. Start Web**
```bash
cd atlhyper_web
npm install && npm run dev
# Access: http://localhost:3000
```

**3. Register the cluster and start Agent (in K8s cluster)**

Sign in as the admin, open Admin → Cluster registry, register the cluster ID, then issue a token (shown only once). The Agent refuses to start without a token.
```bash
export AGENT_MASTER_URL=http://<MASTER_IP>:8081
export AGENT_CLUSTER_ID=my-cluster          # Must match the registered cluster ID exactly
export AGENT_MASTER_TOKEN=<issued-token>

cd cmd/atlhyper_agent_v2
go run main.go
```

### Configuration Reference

#### Master Environment Variables

| Variable | Required | Default | Description |
|----------|----------|---------|-------------|
| `MASTER_ADMIN_USERNAME` | Yes | - | Admin username |
| `MASTER_ADMIN_PASSWORD` | Yes | - | Admin password |
| `MASTER_JWT_SECRET` | Yes | - | JWT signing key; at least 32 bytes |
| `MASTER_ENCRYPTION_KEY` | Yes | - | Key for encrypting stored credentials (model API keys, notification settings); at least 32 bytes |
| `MASTER_ENCRYPTION_PREVIOUS_KEYS` | No | - | Comma-separated old keys used only for decryption while rotating `MASTER_ENCRYPTION_KEY`; data is re-encrypted with the current key on startup |
| `MASTER_SESSION_ACCESS_TTL` | No | `15m` | Lifetime of the web access token. The page renews it in the background with the refresh token (an `HttpOnly` cookie), so staying active never logs you out (1m–1h) |
| `MASTER_SESSION_IDLE_TIMEOUT` | No | `168h` | A login not used for this long expires (at least 10m, at most `MASTER_SESSION_MAX_LIFETIME`) |
| `MASTER_SESSION_MAX_LIFETIME` | No | `720h` | A login must be renewed by signing in again after this long, however active it is (at most 1 year). Logging out or disabling an account ends logins immediately |
| `MASTER_GATEWAY_PORT` | No | `8080` | Web/API port |
| `MASTER_AGENTSDK_PORT` | No | `8081` | Agent data port |
| `MASTER_MCP_PORT` | No | `0` | MCP endpoint port for external AI clients (`/mcp`, Streamable HTTP, read-only tools); `0` disables it. Every request must carry an access token issued to a service account (Admin → Service accounts), or, when `MASTER_MCP_OAUTH_*` are set, an access token from that authorization server |
| `MASTER_MCP_RATE_LIMIT_PER_MINUTE` | No | `120` | MCP requests per minute per service-account token or per member |
| `MASTER_MCP_MAX_RESULT_CHARS` | No | `20000` | Maximum characters of one MCP tool result; longer results are truncated and flagged |
| `MASTER_MCP_OAUTH_ISSUER` | No | - | Issuer of the OAuth authorization server whose access tokens the MCP endpoint accepts (JWT access tokens per RFC 9068, `RS256`, scope `read`). Set all three `MASTER_MCP_OAUTH_*` or none; with them set, MCP clients such as Claude Code connect by signing in and approving instead of using a service-account token. The token's `iss` must equal this value exactly. The token's `iss` + `sub` must match an identity created by web sign-in (`MASTER_OIDC_ISSUER`, same value), so a person signs in to the web once first; tools follow that member's current role, and disabled or unknown members are refused |
| `MASTER_MCP_OAUTH_JWKS_URL` | No | - | JWKS URL of that issuer (`https`); keys are cached for at most one hour |
| `MASTER_MCP_OAUTH_RESOURCE` | No | - | Resource identifier of this MCP endpoint: exactly the URL clients connect to (e.g. `https://mcp.example.com/mcp`, no trailing slash). Tokens must carry it as `aud`. Protected resource metadata (RFC 9728) is served at `/.well-known/oauth-protected-resource/<path>` and at `/.well-known/oauth-protected-resource` |
| `MASTER_PUBLIC_URL` | No | - | Address users open this system at (e.g. `https://atlhyper.example.com`). Used to put an incident link in notifications; when unset, notifications carry no link |
| `MASTER_TIMEZONE` | No | `UTC` | Time zone (IANA name, e.g. `Asia/Tokyo`) used to display times in notification messages. Storage and APIs always use UTC; an invalid name falls back to UTC |
| `MASTER_AGENT_AUTH_MODE` | No | `enforce` | Agent token authentication: `off` / `warn` (accept requests without a valid token, log a warning) / `enforce` (reject them). Any other value fails startup |
| `MASTER_AGENTSDK_MAX_SNAPSHOT_MB` | No | `256` | Maximum size of a single snapshot in MB (applies before and after decompression) |
| `MASTER_LOG_LEVEL` | No | `info` | Log level |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | No | - | OTLP endpoint for AtlHyper's own traces and runtime metrics (standard OpenTelemetry variable). When unset, AtlHyper itself does not appear under "AI apps" or in a service's "Runtime" tab |
| `MASTER_PPROF_PORT` | No | `0` | Port serving only `/debug/pprof/`, so the Agent can capture profiles of the Master on demand; `0` disables it |
| `MASTER_AI_GITHUB_PRIVATE_REPOS` | No | - | Private repositories (`owner/repo`, comma-separated) the AI's GitHub tools may read; empty = public repositories only. Do not list repositories that hold credentials |

#### Agent Environment Variables

| Variable | Required | Default | Description |
|----------|----------|---------|-------------|
| `AGENT_MASTER_URL` | Yes | - | Master AgentSDK URL |
| `AGENT_MASTER_TOKEN` | Yes | - | Cluster token issued by Master (Admin → cluster registry). Sent as `Authorization: Bearer` on every request; the Agent refuses to start without it. Treat as a credential |
| `AGENT_CLUSTER_ID` | No | Auto-detected | Unique cluster identifier (defaults to kube-system UID) |
| `AGENT_CLICKHOUSE_DSN` | No | - | ClickHouse connection URL (enables OTel queries) |
| `AGENT_PROBE_INTERVAL` | No | `30s` | How often the external prober checks which domains are due (each domain's own interval is configured in Master, minimum 30s) |
| `AGENT_PROBE_TIMEOUT` | No | `10s` | Upper bound of one probe |
| `AGENT_PROBE_CONFIG_INTERVAL` | No | `60s` | How often the Agent pulls probe settings from Master and re-reads the routes |

---

## Project Structure

```
atlhyper/
├── atlhyper_master_v2/     # Master (Central Control) — 41k lines
│   ├── gateway/            #   HTTP API Gateway
│   │   └── handler/        #     Handlers (k8s/observe/aiops/admin/slo subdirectories)
│   ├── service/            #   Business Logic (query + operations)
│   ├── datahub/            #   In-Memory Data Store
│   ├── database/           #   Persistent Storage (SQLite)
│   ├── processor/          #   Data Processing
│   ├── agentsdk/           #   Agent Communication Layer
│   ├── mq/                 #   Message Queue
│   ├── aiops/              #   AIOps Engine
│   ├── ai/                 #   AI Assistant (Gemini/OpenAI/Claude/Ollama/Bedrock)
│   ├── slo/                #   SLO Route Updater
│   ├── notifier/           #   Alert Notifications
│   └── config/             #   Configuration
│
├── atlhyper_agent_v2/      # Agent (Cluster Proxy) — 20k lines
│   ├── sdk/                #   K8s + ClickHouse SDK
│   ├── repository/         #   Data Repository (K8s + CH queries)
│   ├── service/            #   Snapshot / Command Services
│   ├── concentrator/       #   OTel Time-Series Aggregation (Ring Buffer)
│   ├── scheduler/          #   Scheduler
│   └── gateway/            #   Agent ↔ Master Communication
│
├── atlhyper_web/           # Web Frontend — 55k lines
│   ├── src/app/            #   Next.js Pages
│   ├── src/components/     #   React Components
│   ├── src/api/            #   API Client
│   ├── src/datasource/     #   Data Source Layer (API + mock fallback)
│   └── src/i18n/           #   Internationalization (Chinese/Japanese)
│
├── model_v3/               # Shared Models (cluster/agent/metrics/slo/command/apm/log)
├── common/                 # Utility Packages (logger/crypto/gzip)
├── cmd/                    # Entry Points
└── docs/                   # Screenshots & translations
```

---

## AIOps Engine

An algorithm-driven AIOps engine implementing automated anomaly detection, root cause localization, and incident lifecycle management. Core design principle: **Explainable algorithms** — every risk score traces back to specific formulas and input metrics, not an ML black box.

### M1 — Dependency Graph (Correlator)

Automatically builds a four-layer directed acyclic graph (DAG) from `ClusterSnapshot`:

```
Ingress ──routes_to──▶ Service ──selects──▶ Pod ──runs_on──▶ Node
                         │
                         └──calls──▶ Service (Linkerd inter-service traffic)
```

- **Data Sources**: K8s API (resource relationships) + Linkerd outbound (service-to-service calls) + OTel Traces (trace links)
- **Graph Structure**: Forward/reverse adjacency lists supporting BFS link tracing
- **Persistence**: Async write to SQLite after each snapshot

### M2 — Baseline Engine (Baseline)

**EMA (Exponential Moving Average) + 3-sigma dynamic baseline**, dual-channel anomaly detection:

**Channel A — Statistical Detection:**

```
EMA_t = alpha x x_t + (1-alpha) x EMA_{t-1}     (alpha = 0.033, equivalent to 60-sample window)
Anomaly Score = sigmoid(|x - EMA| / sigma - 3)   (deviation > 3-sigma = anomaly)
```

| Entity | Monitored Metrics |
|--------|-------------------|
| Node | cpu_usage, memory_usage, disk_usage, psi_cpu/memory/io |
| Pod | restart_count, is_running, not_ready_containers |
| Service (Linkerd) | error_rate, avg_latency, request_rate |
| Ingress (Traefik) | error_rate, avg_latency |

**Channel B — Deterministic Detection (bypasses cold start):**

| Detection | Score |
|-----------|-------|
| OOMKilled | 0.95 |
| CrashLoopBackOff | 0.90 |
| Configuration Error | 0.80 |
| K8s Critical Event (within 5 min) | 0.85 |
| Deployment Unavailable >= 75% | 0.95 |

### M3 — Risk Scoring (Risk Scorer)

Three-stage pipeline from local metrics to global topology:

```
Stage 1 — Local Risk:    R_local = max(R_stat, R_det)
Stage 2 — Temporal Decay: W_time = 0.7 + 0.3 x (1 - exp(-dt / tau))
Stage 3 — Graph Propagation: R_final = f(R_weighted, avg(R_final(deps)), SLO_context)
```

| R_final | Level |
|---------|-------|
| >= 0.8 | Critical |
| >= 0.6 | High |
| >= 0.4 | Medium |
| >= 0.2 | Low |
| < 0.2 | Healthy |

### M4 — State Machine (State Machine)

```
                    R>0.2 sustained >=2min        R>0.5 sustained >=5min
  Healthy ──────────────────▶ Warning ──────────────────▶ Incident
     ^  R<0.15 sustained >=5min  │                            │
     └───────────────────────────┘          R<0.15 sustained >=10min
                                                              │
                                                              ▼
                               R>0.2 immediate relapse     Recovery
                    Warning ◀──────────────────────────────── │
                                                              │
                                           Scheduled check (10min)
                                              Stable ◀────────┘
```

### M5 — Incident Store (Incident Store)

SQLite-persisted structured incident records:

| Data | Content |
|------|---------|
| **Incident** | ID, cluster, status, severity, root cause entity, peak risk, duration |
| **Entity** | Affected entity list (with R_local / R_final / role) |
| **Timeline** | State transition timeline |
| **Statistics** | MTTR, recurrence rate, severity distribution, Top root causes |

### M6 — AI Enhancement (AI Enhancer)

LLM-powered incident analysis with three AI roles:

| Role | Trigger | Description |
|------|---------|-------------|
| **background** | Auto (incident created/escalated) | Fast summary, recommendations, similar incidents. Rate-limited (60s per incident), results cached 24h |
| **chat** | User-initiated | Interactive natural language operations with SSE streaming |
| **analysis** | User-initiated | Deep multi-round investigation (up to 8 rounds x 5 tool calls), structured report with confidence scoring |

- **Multi-Provider**: Gemini / OpenAI / Claude / Ollama / AWS Bedrock (local), each role can route to a different provider
- **Per-Role Budget**: Daily token limit and call limit per role, with fallback provider on budget exhaustion
- **Report Persistence**: All AI reports (summary, root cause analysis, investigation steps) persisted to SQLite

---

## Security

- **Never hardcode** API keys, passwords, or secrets in code
- All credentials use environment variables
- AI API keys are stored encrypted in database (configured via Web UI)
- K8s Secret contents are masked in display

---

## License

MIT

---

## Links

- [GitHub Repository](https://github.com/bukahou/atlhyper)
