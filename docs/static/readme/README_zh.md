# AtlHyper

**面向 AI 时代的次世代 Kubernetes SRE 平台**

[English](../../../README.md) | 中文 | [日本語](README_ja.md)

---

AtlHyper 是一个面向 Kubernetes 的 SRE 平台。它看着一个或多个集群，把指标、链路、日志、SLO、变更和 Kubernetes 的状态整理成带故障链的事件；可以让 AI 模型去调查，并提出由人批准的改动。

它要解决的是一个常见的问题：这些信号通常分散在不同的工具里，出故障时要靠值班的人自己把它们串起来。AtlHyper 把所有信号对到同一组对象上（入口、服务、Pod、节点），维护它们之间的依赖图，算出哪个问题先出现、又影响到了哪些地方。

它由三部分组成：

- **Master（主控）** — 保存状态、判断哪里有问题，提供 API 和网页界面。只有一个。
- **Station** — 每个集群一个。接收并存放这个集群的链路、日志和指标，读 Kubernetes，执行指令。由它去连主控，所以集群不用开放入站端口。
- **Agent** — 每台节点一个。把只有那台节点自己知道的数据发给 Station：CPU、内存、磁盘、网络、各个 Pod 用了多少，打开之后还有容器打印的日志。它上面的应用发的链路、日志、指标也先交给它，由它转给 Station。

配置 Station 的变量仍然叫 `AGENT_*`。

---

## 功能特性

### 事件

- **总览简报** — 首页顶部按规则生成的一段概括（状态、一句标题、几句正文、建议的问题），附请求量、错误率、P95 延迟和风险分。
- **事件与故障链** — 事件由 AIOps 引擎、系统自带的检测或你自己定义的告警条件开立。每起事件都有一条故障链：受影响的成员排在同一条时间轴上，标出各自从什么时候开始、比源头晚多久，每一环都附有证据。
- **归并** — 同一次故障引起的事件会关联起来：下游的事件沿依赖图挂到源头事件下；同时开始的事件（同一项检测、某台节点倒下、同一个工作负载的几个副本）归成一组，只调查一次、只通知一次。恢复后不久又出的问题仍算同一起事件。
- **认领与转交** — 接手一起事件、附上留言转交给别人，或者放手。每一步都记进事件的时间线。
- **复盘** — 事件恢复后写复盘：发现、通知、接手、恢复四个时间，以及影响、根因和后续要做的事。初稿可以由 AI 模型起草，再由人修改并确认，也可以标为「不需要」。

### AI 调查与改动

- **调查** — AI 模型通过只读工具（集群状态、指标、链路、日志、变更，接上 GitHub 后还有代码）查看事件，给出根因、证实了什么、排除了什么、还不确定什么，以及调查的步骤。
- **提问** — 用对话的方式询问集群的情况，使用同一套工具，回答以流式返回。
- **改动方案** — 调查提出具体的改动（重启、扩缩容、回到上一次的镜像、更换镜像、调整资源、抓取剖析）时，AtlHyper 可以把它做成方案。由人批准后，AtlHyper 下发指令、观察一段时间的结果；没有起效且可以改回时就改回去。副本数由 HPA 管理的对象、归自动同步的 Argo CD 应用管理的对象不会被直接修改。
- **自动化档位** — 由管理员决定 AtlHyper 能做到哪一步，见 [自动化与 AI](#自动化与-ai)。

### 信号

- **服务与依赖图** — 按影响排序的服务列表；四层的依赖图（入口、网关与前端、业务、数据）；服务详情包括接口、运行时指标（线程或协程、内存、GC 停顿、连接池）、K8s 事件、配置，以及带前后对比的发布标记。
- **链路** — 按服务和耗时筛选链路，瀑布图、每一段的属性，以及同一个请求的日志。
- **日志** — 搜索与筛选、按级别统计的条数曲线、与链路关联的结构化日志。
- **错误** — 按服务、错误类型和出错的操作把同一种错误合成一条，标明新出现、又出现、变多还是持续，并给出出错的位置、出错请求的共同点、样例和最近的代码改动。
- **变更** — 一条时间线汇总发布、扩缩容、配置改动、Job、节点封锁与重启、Pod 镜像就地改动、AtlHyper 下发的指令和方案，以及设置的改动。能判断出来时标明是谁做的（AtlHyper、Argo CD、HPA、滚动重启、kubectl、定时任务）。
- **SLO 与外部探测** — 按对外域名设定 SLO 目标，查看错误预算和延迟分布，数据来自入口的指标。Station 还会探测每个对外域名，记录能否打开、证书何时到期。
- **基础设施与容量** — 节点的硬件指标与健康状况、21 类 Kubernetes 资源；预测存储卷、节点内存和集群可调度内存什么时候用完；列出申请量与实际用量相差较大的工作负载（调整可以做成方案）。
- **AI 应用** — 集群里调用大模型的服务（包括 AtlHyper 自己），数据来自遵循 OpenTelemetry GenAI 约定的链路：调用次数、token 用量、错误；服务记录了的话，还能看到提示词和回答。
- **按需剖析** — 对容器上有名为 `pprof` 端口的 Pod 抓取 CPU、堆内存或协程剖析。
- **采集状态** — 顶栏显示各类信号（指标、链路、日志、SLO、Kubernetes）的数据有多新，以及采集器是否在线。

### 运维与管理

- **多集群** — 登记集群，为每个集群的 Station 签发令牌。
- **集群操作** — 重启 Pod 和工作负载、扩缩容、更换镜像、封锁与解封节点。下发之前，弹窗会列出相关的事实与提醒。
- **通知** — 邮件（SMTP）和 Slack（Webhook）。支持路由规则、静默、抑制、分组、重复提醒、重试和发送记录。系统自带的检测可以逐项关闭。
- **权限与登录** — 四个权限等级；谁能进来只看一份成员名单，用自己设的密码或 OpenID Connect 提供方登录；服务账号的令牌用于 MCP 入口。
- **审计日志** — 谁在什么时候做了什么，结果如何。
- **MCP 服务端** — 一个可选的入口，让 Claude 等 AI 客户端使用 AtlHyper 的只读工具。连接时登录 AtlHyper、点允许就行，不需要另外的授权服务器。
- **GitHub** — 接上 GitHub App 后，AI 可以读代码和提交记录，发布也能显示带进来了哪些提交。
- **多语言** — 网页界面支持中文、日文和英文。

---

## 自动化与 AI

所有 AI 功能都需要模型。在管理员到 **设置 → AI** 添加模型提供方并分配给用途之前，这些功能都不会运行。支持的提供方：OpenAI、兼容 OpenAI 的服务（vLLM、LM Studio、各种网关）、Anthropic、Google Gemini、Ollama、AWS Bedrock。模型可以自由配置，AtlHyper 不依赖某一个特定的模型。

| 用途 | 用在哪里 |
|------|----------|
| 事件摘要（`background`） | 事件的简短摘要 |
| 调查（提问）（`chat`） | 提问页 |
| 深度分析（`analysis`） | 事件调查与复盘初稿 |

每种用途可以分别指定提供方、每日与每月的 token 和调用次数上限，以及上限用完后换成哪个模型。

AtlHyper 能做到哪一步，由下面四个档位之一决定：

| 档位 | 会发生什么 | 默认 |
|------|------------|------|
| 0 只看 | 不自动调查，调查由人手动发起 | |
| 1 调查 | 达到所选严重度的事件会自动调查；不生成方案 | 是（给「深度分析」分配了模型之后） |
| 2 批准后动手 | 调查提出的改动做成方案，等人批准 | 关闭；由管理员打开 |
| 3 自己动手 | 符合白名单的方案不等批准直接执行；其余和 2 档一样等批准 | 关闭；由管理员打开 |

3 档的白名单只能放重启、扩缩容、回到上一次的镜像和抓取剖析，并且每一条都限定对象类型和命名空间。更换镜像和调整资源始终需要人批准。`kube-*` 命名空间与 AtlHyper 自己的命名空间里的改动、把副本调到 0、改和所调查的事件没有关系（按 AtlHyper 自己的记录）的对象，写进白名单也要人批准。

---

## 技术栈

| 组件 | 技术 | 说明 |
|------|------|------|
| **Master** | Go 1.26 + net/http + SQLite（或自己的 MySQL／TiDB） | 给网页与 API；状态、AIOps 引擎、AI、方案、通知、MCP 入口 |
| **Station** | Go 1.26 + client-go；OpenTelemetry Collector；ClickHouse | 集群快照、指令执行、外部探测；接收、存放、查询链路、日志和指标 |
| **Agent** | 一个程序，里面编进了 node_exporter 与 OpenTelemetry Collector 的库 | 一台节点与上面的 Pod 的指标；打开之后还有容器日志；转交这台节点上的应用发的数据 |
| **Web** | Next.js 16 + React 19 + TanStack Query + Zustand | 网页界面，导成静态文件编进主控；图表与依赖图用 SVG 绘制 |
| **AI** | OpenAI（及兼容）/ Anthropic / Gemini / Ollama / AWS Bedrock | 调查、对话、摘要和复盘初稿 |

---

## 系统架构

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

## 界面截图

### 总览
顶部的简报，请求量、错误率、P95 延迟和风险分，以及需要关注的服务、对外入口、节点、日志、事件和变更。

![总览](../img/01-overview.png)

### 事件
进行中和已恢复的事件、最近 7 天每天的事件数，以及反复出问题的对象。

![事件](../img/02-incidents.png)

### 事件详情
影响范围、同一条时间轴上的故障链（源头、它的依赖、归到它下面的事件），以及每一段的证据。

![事件详情](../img/03-incident-detail.png)

### 变更
发布、扩缩容、配置改动、Job 和节点的事件汇总在一条时间线上，并标明是谁做的。

![变更](../img/04-changes.png)

### 服务
按影响排序的服务，附请求量、错误率和延迟。

![服务](../img/05-services.png)

### 依赖图
四层（入口、网关与前端、业务、数据）；右侧显示选中服务的详情。

![依赖图](../img/06-service-map.png)

### 服务详情
一个服务的状态、接口、运行时指标、K8s 事件和发布标记。

![服务详情](../img/06-service-detail.png)

### 错误
按服务、类型和操作合并的错误，标明新出现、又出现、变多还是持续。

![错误](../img/07-errors.png)

### AI 应用
调用大模型的服务：按用途统计的调用次数、token 用量和错误。

![AI 应用](../img/08-ai-apps.png)

### 基础设施
节点的 CPU、内存、磁盘、Pod 以及硬件健康状况。

![基础设施](../img/09-infra.png)

### 容量
存储卷和内存什么时候用完，以及申请量与实际用量相差较大的工作负载。

![容量](../img/09-infra-capacity.png)

### 日志
按级别和服务统计的条数曲线。日志正文要「查看者」权限才显示，[从容器收来的](#收容器的日志)要「运维」权限；访客只看得到条数。

![日志](../img/10-logs.png)

### 链路
一个服务的请求数、错误率、P95 和最慢的一段。链路列表与详情要「查看者」权限才显示。

![链路](../img/11-traces.png)

---

## 数据流

### Station ↔ Master

```
[快照]   Station ──▶ Master
         Kubernetes 资源与事件，加上从 ClickHouse 查出的按时间窗聚合的数据
         （服务、服务之间的调用、入口 SLO、节点指标、日志）

[指令]   Master 队列 ◀── Station 轮询 ──▶ 执行 ──▶ 结果 ──▶ Master
         写：重启、扩缩容、更换镜像、调整资源、封锁 / 解封节点
         读：链路、日志、指标和探测结果的查询；Pod 日志；ConfigMap 与 Secret 的值；抓取剖析

[心跳]   Station ──▶ Master（连接状态）
```

只存在于 ClickHouse 里的数据（单条链路、日志正文、较长的时间范围）按需经指令通道取回，Master 自己从不连接 ClickHouse。

### 遥测管道

```
[链路、日志、指标]  应用 ──▶ Agent ───────────▶ Collector ──▶ ClickHouse
[节点指标]          节点上的 Agent ───────────▶ Collector ──▶ ClickHouse
[外面的机器]        Agent ──────▶ 主控 ────────▶ Collector ──▶ ClickHouse
[容器日志]          日志文件 ──▶ Agent ────────▶ Collector ──▶ ClickHouse
[Pod 指标]          kubelet ────────▶ Agent ───▶ Collector ──▶ ClickHouse
[入口指标]          Ingress 或网关 ────────────▶ Collector ──▶ ClickHouse
[探测结果]          Station 的探测（OTLP） ────▶ Collector ──▶ ClickHouse
                                                 └── 都在 Station 里 ───┘
```

Station 读取 Collector 的 ClickHouse exporter 写入的标准表。入口指标按中立的名字查询（`ingress_request_total`、`ingress_request_duration_bucket`），由 Collector 把 Ingress 或网关的指标换成这两个名字；安装包对社区版 ingress-nginx、Traefik 与 Cilium 的 Gateway API 做了这件事。服务之间的调用来自链路，因此不需要服务网格。容器日志只收你写明的命名空间。

---

## 部署

### 装到 Kubernetes（Helm）

一条命令把主控、Station，以及每台节点一个的 Agent 装进一个命名空间，登记好集群并连上。

需要：

- Kubernetes 1.29 或更新，Linux 节点（amd64 或 arm64），Helm 3.14 或更新。见[支持哪些环境](#支持哪些环境)。
- 有默认的 StorageClass（或指定 `persistence.storageClass`），能建共 21 GiB 的存储卷。
- 能建 ClusterRole 的权限。
- 建议有 metrics-server：节点与 Pod 的 CPU、内存用量从它来。
- 集群启用了 Pod Security Standards 时，命名空间要设成 `privileged` 级别：Agent 要用节点的网络和文件系统。

不需要 OpenTelemetry Operator 和 cert-manager。

```bash
git clone https://github.com/bukahou/atlhyper.git && cd atlhyper

helm install atlhyper ./deploy/helm/atlhyper \
  --namespace atlhyper --create-namespace \
  --set clusterId=my-cluster
```

**v4 还没有正式版**，上面这条命令要的镜像还不存在。在那之前用 `dev` 分支，并自己写明镜像：[controller](https://github.com/bukahou/atlhyper/pkgs/container/atlhyper-controller) 与 [station](https://github.com/bukahou/atlhyper/pkgs/container/atlhyper-station) 各取最新的那个 `dev-…` 标签。两个标签多半不同：只有改到的那一个才会重新构建。

```bash
git clone --branch dev https://github.com/bukahou/atlhyper.git && cd atlhyper

helm install atlhyper ./deploy/helm/atlhyper \
  --namespace atlhyper --create-namespace \
  --set clusterId=my-cluster \
  --set master.imageTag=<controller-tag> --set station.imageTag=<station-tag>
```

`clusterId` 是这个集群在 AtlHyper 里的名字。镜像从 GitHub 的容器仓库（ghcr.io）拉，用的是安装包写着的正式版本（`Chart.yaml` 的 `appVersion`）。要用别的版本时，把 `image.tag` 设成 [controller](https://github.com/bukahou/atlhyper/pkgs/container/atlhyper-controller)、[station](https://github.com/bukahou/atlhyper/pkgs/container/atlhyper-station) 两个镜像已发布的标签；两个标签不同时，分别设 `master.imageTag`、`station.imageTag`。

打开页面，用 `admin` 和生成的密码登录：

```bash
kubectl -n atlhyper get secret atlhyper-secrets -o jsonpath='{.data.MASTER_ADMIN_PASSWORD}' | base64 -d; echo
kubectl -n atlhyper port-forward svc/atlhyper-controller 8080:8080    # 然后打开 http://localhost:8080
```

然后打开**环境体检**（缺数据时总览最上面有链接，平时用 ⌘K 找得到）：它写明认出了你的集群是什么样、哪些数据到了、没到的怎么开。

默认网页与接口只在集群内访问得到，不建 Ingress、NodePort、LoadBalancer。要对外提供网页，用 `ingress.*` 或 `gateway.*`（Gateway API），并走 HTTPS：浏览器只在 HTTPS 或 localhost 下保留登录。

#### 接上应用

应用把链路、日志、指标（OTLP）发到 `http://atlhyper-otel-collector.atlhyper.svc:4317`（gRPC）或 `:4318`（HTTP）。健康检查的链路不收：`/actuator/health`、`/healthz`、`/livez`、`/readyz`、`/health`，以及 `/-/healthy`、`/-/ready`。

- **应用那台节点上的 Agent 先收下**，再转给 Station。Station 重启的那一会儿，收下的由它攒在内存里；装满了就不再收，由 SDK 隔一会儿重发。哪些数据是哪个 Pod 发的，Station 照样认得出，应用里什么都不用设。
- **限制应用能连到哪里的网络策略**，要放行节点地址上的 TCP 端口 19317（gRPC）与 19318（HTTP），Cilium 里是 `host` 这个实体：Agent 用的是节点的网络。
- **用不了 Agent 的时候，让应用直接发给 Station。** 有两种情况：应用跑在没有 Agent 的节点上（Windows、虚拟节点）；Agent 认不出这个集群的网络。Agent 只放自己那台节点和它上面的 Pod 进来。flannel（k3s）与 Cilium 认得出，有测试；Calico 以及 EKS、GKE、AKS、kind 自带的网络接 Pod 的办法一样，也认得出。OVN-Kubernetes（OpenShift）、Antrea、Weave，以及用 macvlan、ipvlan 接出去的 Pod 认不出：应用的连接也会被拒绝，Agent 的日志里会写。地址还是同一个：

  ```bash
  helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values \
    --set agent.applications.route=station
  ```
- **应用只送一部分链路时**，只要链路里写着送了几成（`tracestate` 里的 `ot=th:`，采集器的 `probabilistic_sampler` 会写），每秒请求数与次数就按比例乘回去。各语言 SDK 默认的采样不写它。应用同时发 `http.server.request.duration` 这个指标的话，AtlHyper 拿两边对一对、在服务上标出来，这时的次数只是收到的。错误率与延迟两种情况都是对的。
- **应用先发给你自己的采集器再转过来时**，给那个采集器加上 `k8sattributes` 处理器。数据里没有 Pod 的名字，AtlHyper 就说不出服务跑在哪。

#### 装了什么

| Pod | 做什么 | 容器 | 存储卷 |
|-----|--------|------|--------|
| `atlhyper-controller-…` | 主控（Master），网页与接口也由它给 | `controller` | `atlhyper-controller-data` 1 GiB |
| `atlhyper-station-0` | Station：接收遥测数据（`collector`）、存放（`clickhouse`）、读 Kubernetes 与执行指令（`station`） | `clickhouse`、`collector`、`station` | `atlhyper-station-data` 20 GiB |
| `atlhyper-agent-…` | Agent，每台节点一个 | `agent` | - |

安装包总是把一个主控和一个 Station 装在一起，还不能只装一个 Station、让它连到别的集群里的主控。

#### 支持哪些环境

| | 环境 | 要知道的 |
|---|---|---|
| **正式支持** | 自己装的 Kubernetes 与 k3s，1.29 或更新；amd64、arm64 的 Linux 节点；应用发 OpenTelemetry 的，或什么都不发的；集群外面的 Linux 机器，见[接外面的机器](#接外面的机器) | 这里出的问题算缺陷，请报给我们。入口的请求数、错误率、延迟从社区版 ingress-nginx、Traefik 与 Cilium 的 Gateway API 取，见[入口的请求](#入口的请求) |
| **能用，会少几样** | EKS、GKE、AKS 的普通节点；Envoy Gateway、Istio、Linkerd；OpenShift；应用只有 Prometheus 指标的；集群外面的 Mac（Apple 芯片） | 托管集群的控制面看不到。别的网关与服务网格只有外部探测。OpenShift 要放行 Agent（用节点的网络与文件系统），要设 `agent.applications.route=station`，它的 Route 不读。应用的 Prometheus 指标不收 |
| **不支持** | Windows 节点；GKE Autopilot、EKS Fargate；只有 IPv6 的集群；F5 的 NGINX Ingress Controller 的请求数；不是 HTTP 的入口 | 混着 Windows 节点的集群里，那几台不装，别的照常；上面的应用要发数据的话，设 `agent.applications.route=station`。Autopilot 与 Fargate 不许装 Agent。接收数据的端口只听 IPv4 |

到现在为止，AtlHyper 只在 Kubernetes 1.32 加 Cilium 上跑过比较久。另外，每次发布正式版之前，会在 GitHub 的机器上起三个单节点的 k3s 1.35，入口分别是 Traefik、社区版 ingress-nginx 与 Cilium 的 Gateway API，用 `size=small` 装上，发一批请求，核对页面上的数与发出去的一样。第四个接一台外面的机器，中间断一阵网，核对没有丢、也没有算两遍，脚本、容器和日志都看得到。表里别的来自那些产品的文档，与不连真实集群的测试，和你看到的不一样时请告诉我们。

#### 常用设置

全部说明在 `deploy/helm/atlhyper/values.yaml`。以后要改哪一项，在[升级](#升级)的命令后面加上它，如 `--set station.rbac.readOnly=true`。

| 设置 | 默认 | 说明 |
|------|------|------|
| `telemetry.enabled` | `true` | `false` 只装主控，以及不带 Collector 和 ClickHouse 的 Station：资源、事件、变更和操作可用；没有链路、日志、指标和 SLO |
| `station.rbac.readOnly` | `false` | `true` 时 Station 只能读：重启、扩缩容、换镜像、改资源、删 Pod、封锁节点都会被拒绝 |
| `station.rbac.readSecrets` | `true` | `false` 时不给读 Secret 的权限：网页上没有 Secret 列表，看不了里面的内容，也不记录哪个 Secret 改过 |
| `secrets.existingSecret` | - | 用自己的 Secret，不生成密钥 |
| `master.database.type` | `sqlite` | `sqlite`：主控卷上的一个文件；`mysql`：自己的 MySQL 或 TiDB，见[下文](#把-atlhyper-自己的数据放在你的-mysql-或-tidb-里) |
| `master.database.existingSecret` | - | 选 `mysql` 时：放着数据库连接地址的 Secret，键是 `MASTER_DB_DSN` |
| `station.retention` | `168h` | 链路、日志、指标留多久。第一次安装时设好，之后再改不起作用。更久以前的见[下面](#能看多久) |
| `station.clickhouse.persistence.size` | `20Gi` | 存链路、日志、指标的卷有多大。只能加大，见[升级](#升级) |
| `station.clickhouse.holdInMemory` | `60s` | 新到的数据先在 ClickHouse 的内存里留多久再写到卷上，`10s` 到 `5m`；`0s` 当场就写。留着的时候照样查得到，正常重启不丢；ClickHouse 被强行结束、节点断电时，最多丢这么久的。当场就写会把同样的数据反复重写，很磨小容量的固态盘。外接的 ClickHouse 不用它 |
| `station.clickhouse.enabled`、`station.clickhouse.externalEndpoint`、`station.clickhouse.externalPassword` | `true`、-、- | 接已有的 ClickHouse（`host:9000`，不带 TLS；一个集群一个库），必须给密码 |
| `agent.nodeExporter.enabled`、`agent.nodeExporter.existingAddress` | `true`、- | 用已有的 node_exporter，见[下面](#用已有的-node_exporter) |
| `agent.applications.route` | `agent` | `agent`：应用发给自己那台节点上的 Agent。`station`：直接发给 Station，见[什么时候要这样](#接上应用)。`prepare`：[从 `station` 换到 `agent`](#升级) 时用，中间不断 |
| `agent.containerLogs.namespaces` | `[]` | 收哪些命名空间里容器打印的日志，见[下面](#收容器的日志) |
| `agent.kubelet.enabled` | `true` | Pod 与容器用了多少 CPU、内存，存储卷用了多少，由每个 Agent 向自己那台节点的 kubelet 读；`false` 时不采，Agent 也就没有任何 Kubernetes 账号 |
| `agent.diskHealth.enabled` | `false` | 节点上每块盘的健康（SMART）：固态盘还能用多久，有没有读不出的扇区。打开后每台节点多一个特权容器，见[下面](#盘的健康) |
| `station.collector.scrape.ingress` | `true` | SLO 用的入口请求数、错误率与延迟。认得出哪几种、哪种要自己开，见[下面](#入口的请求) |
| `station.collector.scrape.ciliumEnvoy` | `auto` | 只管其中 Cilium 的 Gateway API；`false` 是不要它 |
| `station.collector.scrape.ciliumDrops` | `false` | 各节点丢了多少包、为什么，来自 Cilium 的 Hubble（要先打开它的 `drop` 指标）；只作参考，不会告警 |
| `station.collector.scrape.middleware` | `true` | 集群里数据库与缓存自己的状态，按容器镜像认：TiDB（连同 PD、TiKV），与没有设密码的 Redis、Valkey。Station 与它的采集器每分钟连一次它们的 Pod，只读，不去试密码；设了密码的 Redis、PostgreSQL、MySQL [要给一个只读账号](#数据库与缓存的只读账号)，没有给时也列出来，写明缺什么。写 `false` 时照样列出来，但一个都不连 |
| `master.extraEnv` | `[]` | [配置参考](#配置参考)里的任何变量，如[用外部账号登录](#用外部账号登录)、[发件服务器](#成员与密码)。密码用 `valueFrom` 从自己的 Secret 里取 |

#### 用已有的 node_exporter

Agent 自己读节点，指标名与 node_exporter 的一样。它不为这个开端口，你原来的 node_exporter 照旧跑着就行。想改用你自己的那一个时，写明从节点上看它的地址：

```bash
helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values \
  --set agent.nodeExporter.enabled=false \
  --set agent.nodeExporter.existingAddress=127.0.0.1:9100
```

它只听节点自己的地址时，写 `'$(NODE_IP):9100'`，要带单引号：在每台节点上会换成那台的地址。IPv6 写 `'[$(NODE_IP)]:9100'`。

它要在节点上用普通的 HTTP、不用登录就读得到。跑在 Pod 网络里、又没把端口开到节点上的接不了；只能用 HTTPS 或要登录的也接不了。哪台节点上没有 node_exporter，那台就没有硬件指标。

#### 收容器的日志

默认不收。应用已经用 OpenTelemetry 发日志的，用不着这一项。别的（比如数据库），写上它所在的命名空间，Agent 就会收那里的容器打印到标准输出和标准错误的内容：

```bash
helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values \
  --set agent.containerLogs.namespaces='{database,shop}'
```

- 应用已经用 OpenTelemetry 发日志的命名空间不要写进来，否则每一行会存两份。AtlHyper 自己所在的命名空间不能写。
- 节点上还留着的旧日志也会收，最多往回 7 天。连不上 Station 时 Agent 会等着，之后从停下的地方接着收；只有节点在这期间已经清掉的会丢，比如被删的 Pod 的日志文件。
- 每一行是一条日志，所以一段堆栈会变成好几条。只有行里用常见的写法写明了级别（JSON、`level=…`、klog、`[时间] [级别]`）才会填上级别。
- 在日志页按命名空间找它们：它们没有服务名。也因为这样，AtlHyper 判断错误日志有没有变多时不算它们。
- 它们的正文要「运维」以上的权限才能看，和直接看 Pod 日志一样，见[权限等级](#权限等级)。「查看者」只看得到有几条。写上一个命名空间之前，先看看那里的容器会打印些什么。
- 打开之后，Agent 还会以只读方式挂上节点的 `/var/log/pods`，它的 Collector 会加进 root 组（这些文件归 root 组）。每台节点的 `/var/lib/atlhyper-agent` 下面会记着读到了哪里。

再设一次会整个换掉原来的名单。`--set agent.containerLogs.namespaces=null` 重新关掉。

#### 入口的请求

SLO 页要的是入口的请求数、失败数与耗时。下面三种由 Station 自己找，在哪个命名空间都行；同时用几种的，几种都收：

| 入口 | 要做什么 |
|------|----------|
| Traefik，包括 k3s 自带的那一个 | 不用做：它的指标默认就开着 |
| 社区版 ingress-nginx，包括 RKE2 自带的那一个 | 把它的指标打开，见下面。另外它从 2026 年 3 月起没有人维护了 |
| Cilium 的 Gateway API | 不用做：它里面 Envoy 的指标默认就开着 |

ingress-nginx 装好时指标是关着的。用它的 Helm 安装包装的：

```bash
helm upgrade ingress-nginx ingress-nginx --repo https://kubernetes.github.io/ingress-nginx --version <version> \
  --namespace ingress-nginx --reuse-values --set controller.metrics.enabled=true
```

直接应用清单装的，给 controller 的参数加上 `--enable-metrics=true`，再加一个名叫 `metrics`、号码是 10254 的容器端口。「环境体检」页给的命令已经填好你那边的名字。

- 域名从 Ingress、HTTPRoute 与 Traefik 的 IngressRoute 里认。
- Traefik 把后端写成一个由几段拼起来的名字，Station 拿它与集群里真的 Service、路由去对。一个都对不上、或对得上不止一个的，写成「认不出后端」，不判好坏。
- 一个 Service 的 Pod 一个都不剩时，Traefik 直接回 503，不记在这个 Service 名下：错误率看不出来，要看外部探测。
- gRPC 出错时状态码仍是 200，在入口这一层算成功。以链路算出来的服务错误率为准。
- Traefik 的耗时只分四档（到 0.1、0.3、1.2、5 秒）。这时 P95 是估的，页面上会写明，也只在分档本身就能证明的时候才说这个入口慢。分得细一些就准了：用 Traefik 的 Helm 安装包装的设 `metrics.prometheus.buckets`，k3s 上应用下面这份：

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

入口所在的命名空间有 NetworkPolicy 时，要放行 Station 的 Pod 访问它的指标端口。

#### 数据库与缓存的只读账号

集群里的 PostgreSQL、MySQL、MariaDB 与设了密码的 Redis 认得出来，但要给一个只读账号，才看得到它们自己的数（连接、每秒多少、命中率、大小、主从）。「中间件」页点进那一套，三步都写好了，照着抄；下面是同样的内容。没有给的照样列出来，别的数据不受影响。集群外面的数据库不在这里：只从链路里看得到谁在用、多慢。

1. 用管理员登录它（分主从的登录主），建账号。`CHANGE_ME` 换成你定的密码，只用字母与数字最省事。

PostgreSQL：

```sql
CREATE USER atlhyper WITH PASSWORD 'CHANGE_ME';
GRANT pg_monitor TO atlhyper;
```

MySQL：

```sql
CREATE USER 'atlhyper'@'%' IDENTIFIED BY 'CHANGE_ME';
GRANT PROCESS, REPLICATION CLIENT ON *.* TO 'atlhyper'@'%';
GRANT SELECT ON performance_schema.* TO 'atlhyper'@'%';
```

MariaDB：

```sql
CREATE USER 'atlhyper'@'%' IDENTIFIED BY 'CHANGE_ME';
GRANT PROCESS, REPLICA MONITOR ON *.* TO 'atlhyper'@'%';
GRANT SELECT ON performance_schema.* TO 'atlhyper'@'%';
```

Redis（每个实例都执行一次；没有写进它的配置文件的话，它重启之后要再执行一次）：

```
ACL SETUSER atlhyper on '>CHANGE_ME' resetkeys resetchannels -@all +info
```

Redis 也可以不建，直接用现有的密码：下一步去掉 `username` 那一行。

2. 放进 Station 那个命名空间的 Secret，名字固定是 `atlhyper-middleware`。键是 `<种类>.<命名空间>.<名字>.username` 与 `….password`：种类是 `postgresql`、`mysql`（MariaDB 也是）、`redis`，名字是「中间件」页上那一套的名字。它只接受加密的连接时再加一项 `….tls=true`（只加密，不核对证书）。

```bash
kubectl create secret generic atlhyper-middleware -n atlhyper \
  --from-literal='postgresql.shop.orders-db.username=atlhyper' \
  --from-literal='postgresql.shop.orders-db.password=CHANGE_ME' \
  --dry-run=client -o yaml | kubectl apply --server-side --field-manager=postgresql.shop.orders-db -f -
```

每一套用自己的 `--field-manager`，以后加第二套时第一套的几项还在。

放好就行，不用重启什么：两分钟左右就有数，别的数据不断。以后换账号也一样。

- **看得到什么**：几句都只给看状态的权限，没有读表、读键的权限。`pg_monitor` 与 `PROCESS` 看得到别人正在执行的语句，AtlHyper 不收它们
- **账号在哪**：只在那个 Secret 里，挂进 Station 的 Pod，Station 不需要读 Secret 的权限；不经过主控，不进数据库、接口与日志
- **换密码**：在它里面改好之后，用新的密码再做一遍第 2 步。忘了改 Secret 时，原来有数的那一套会提醒一次
- **放错了**：命名空间或名字写错、还是占位的密码、头尾带了空格的，「中间件」页说得出是哪一份；放错的不影响 Station 起来
- **不要了**：从 Secret 里去掉那几项（全都不要时 `kubectl delete secret atlhyper-middleware -n atlhyper`），再在它里面 `DROP USER`（Redis 是 `ACL DELUSER atlhyper`）。卸载 AtlHyper 不会删这个 Secret

```bash
kubectl patch secret atlhyper-middleware -n atlhyper --type=json -p '[
  {"op": "remove", "path": "/data/postgresql.shop.orders-db.username"},
  {"op": "remove", "path": "/data/postgresql.shop.orders-db.password"}]'
```

#### 接外面的机器

虚拟机、裸机、开发机可以和一个集群放在一起看。每台都看得到 CPU、内存、磁盘、网卡、温度，硬件有没有问题，磁盘多久会写满，脚本跑没跑、成没成，Docker 容器和日志。它不再送数据、脚本失败了或没按时跑、容器停了，都会通知你。上面的应用用了 OpenTelemetry 的，选上以后也看得到服务、链路和错误。

1. 在「基础设施」页点「加一台机器」，要管理员。填名字，选归在哪个集群下面看，选收什么：系统日志、Docker 容器、另外的日志文件。
2. 登进那台机器，跑给你的那条命令：

```bash
curl -fsSLo atlhyper-machine.sh https://atlhyper.example.com/machines/install.sh && sudo sh atlhyper-machine.sh --to https://atlhyper.example.com --token atlm_...
```

3. 第一批数据到了，那个小窗自己会变成「收到了」，一般在一分钟内。

命令里的地址就是你现在打开网页用的那个；配了 `MASTER_PUBLIC_URL` 的用它。可以在小窗里改：要写那台机器连得到的，所以不能是 `localhost`。是机器去连主控，没有谁去连机器：它不用开端口，在路由器后面也行。IP 加端口和域名一样能用。`http://` 开头的，令牌、指标和日志在路上看得到，只在信得过的内网里这样用。

| | |
|---|---|
| 装了什么 | AtlHyper Agent：一个程序、一个 systemd 服务。从主控下载，不用连外网，核对校验和；里面是 node_exporter 与 OpenTelemetry Collector 的库。服务用系统用户 `atlhyper-machine`，没有选容器时没有任何特权。另有一个平时不跑的服务，只在更新时换程序，见[权限与端口](#权限与端口)；还有一个每小时跑一下，读[盘的健康](#盘的健康)。还有一个小命令 `atlhyper-run`，给 cron 里的脚本用。机器上原来就有的 node_exporter、Collector 不用，也不改 |
| 占多少 | 下载约 29 MB，磁盘约 100 MB，内存约 25 MB。应用送得再多、攒着的再多，内存也不超过 250 MB：快到的时候先不收应用的，机器自己的指标留到最后。选了容器的，查容器时 Docker 自己也会多用内存：一台 1 GB 的机器上约 110 MB，大半在交换区。连不上主控时，等着送的最多再占 300 MB 磁盘：指标 200 MB，约够半天；日志 100 MB。选了容器的再多 300 MB，选了应用的链路再多 150 MB。装的时候那台机器要有 800 MB 空闲，选了容器再多要 400 MB，选了应用的链路再多要 200 MB |
| 送什么 | 每 15 秒一次机器的指标：都是数字，和系统、磁盘、网卡的名字，还有用得最多的那些程序的名字（[关得掉](#谁在用)）。大约每分钟一次 systemd 定时器上一次什么时候跑的、成没成。其余的由你选：系统日志（警告以上、全部，或不收），Docker 的容器和它们的日志，你点名的日志文件。一台机器每分钟最多存 1 MB 日志，没存下来的有多少，机器页上写着 |
| 能读到什么 | 收系统日志，服务在 `systemd-journal` 组里。**日志文件只读在那台机器上跑命令时点名的那几个：** 名单写在 `/etc/atlhyper-machine/files`，只有 root 改得了，跑命令时会打出来；有人在旁边放一个指到别处的链接，不会跟过去。点名的文件要让别的用户也读得到；在 Debian、Ubuntu 上，只给 `adm` 组读的也行。读不了的，机器页上写着是哪一个。点名之前就在文件里的不送，从点名那一刻起写的才送。**看容器要的权限大得多：** 服务就能用 Docker 的套接字、能读任何文件，和 root 一样大。不放心就把「Docker 容器」的勾去掉；原来选过的，再跑一次命令收回权限Linux 5.13 起，这个服务起来时还把自己关在用不到的地方外面（Landlock）：你的文件里它只读得到点名的日志文件所在的那几个目录，就算为 Docker 得了特权也一样。这样的目录换成了另一个时，它自己重新起来一次。 |
| 要什么 | 带 systemd 235 或更新的 Linux，amd64 或 arm64；或者 Mac，见下面「在 Mac 上」；连得到主控；时钟要准 |
| 不支持 | Windows，Intel 芯片的 Mac、macOS 12 及更早的 Mac，和没有 systemd 的 Linux，如 Alpine |

- **没有数据了。** 满 5 分钟通知你，只是关机了、断网了也会：从外面看它们是一样的。几台一起停的合成一条。平时会关机的机器，勾上「这台机器平时会关机」，就只记下来。主控或 Station 自己不在的那段时间不算。
- **一段时间连不上主控。** 机器把数据存着，连上以后补传。有一个例外：主控前面的代理自己回了 429、502、503、504 以外的代码，比如 Cloudflare 的隧道断了时回的 530。Agent 把这种回答当成最终的，那段时间的数据就没有了。
- **改收什么。** 在机器的页面上，或在「设置」的「集群」里打开那台机器的菜单，选「改收什么」。机器一分钟内自己换上。少读一个文件，改完就生效；多读一个文件，或要多给权限的（比如容器），机器页上会说要在那台机器上跑一次 `sudo /opt/atlhyper-machine/bin/atlhyper-agent update`，地址和令牌用它原来的，安装脚本先核对过再跑，见[权限与端口](#权限与端口)。
- **更新。** 主控升级以后，机器页和「设置」的「集群」里写着每台装的是哪一版、有没有新的。管理员点「更新」，那台机器自己下载、核对签名、换上，中间停几秒，没送完的数据都留着；三分钟内新的没有把指标送到，就自动换回原来那一版，页面上写着为什么。「更新全部」一台成了再换下一台，有一台没有换成就停下。打开「自动更新」，主控升级之后机器自己一台一台换；默认关着。主控带着的那一版没有签名时（比如自己构建的镜像），只能在那台机器上跑 `sudo sh atlhyper-machine.sh --update`；这一条什么时候都能用。装得早的机器，跑过一次它才有这个功能。
- **早先装的机器** 上是几个程序、几个服务，照样能用。把机器页上给的命令再跑一次就换成一个：没有送完的、日志读到哪了都接着用，不丢，也不会重复；旧的服务与程序会拿掉。
- **systemd 定时器跑的脚本** 不用改，自己就会出现：上一次什么时候跑的、成没成。用了多久、退出码不知道。系统自带的定时器收在一起，失败了才列出来。
- **cron 跑的脚本** 要在命令前面加上 `/usr/local/bin/atlhyper-run`、一个名字和 `--` 才会出现。脚本本身不用改，输出和退出码都和原来一样。不是 root 跑的，先跑一次 `sudo atlhyper-run --allow <用户>`。

```
0 * * * * /usr/local/bin/atlhyper-run sync-orders -- /srv/sync-orders.sh
```

- **脚本失败了、没有跑。** 两样都会通知。平时多久跑一次，是从最近几次推出来的，跑过 3 次、看满一天以后才判；过了该跑的时刻，再等平时间隔的一半（最少 10 分钟，最多 6 小时）还没有跑，就算没跑。隔的时间忽长忽短的、每月才一次的不判，机器关着的那段不算。在脚本的菜单里可以让它不再提醒。
- **容器停了。** 平时一直开着的容器停下来，5 分钟后没有再起来、也没有删掉，就通知。Docker Compose 起的开满 10 分钟、别的开满一天，才当成平时一直开着的。是自己退出的还是有人停的，从外面看是一样的。一次性的、没有起名字的、整组一起停的、机器重启之后没有起来的不说。
- **日志。** 在「日志」页右上角选那台机器。和 Pod 的日志一样要「运维」这一级，并记进审计。「错误日志比平时多」那种检测不看外面的机器。
- **换令牌。** 在「设置」的「集群」里，打开那台机器的菜单，选「换一枚令牌」，再到机器上跑新的命令。旧的当场作废。令牌只能送这一台的数据，读不到任何东西。
- **主控的地址变了。** 用新地址再跑一次命令；换一枚令牌就会给你一条。不会重新下载，还没送的会送到新地址。
- **拿掉。** 在那台机器上跑 `sudo sh atlhyper-machine.sh --remove`，只拿掉 AtlHyper Agent，别的不动：你自己装的 node_exporter、Collector 照样在跑，文件一个不少。有一样会留下：cron 里还有脚本经 `atlhyper-run` 跑时，它会留着，不然那些脚本就不跑了；命令会列出是哪几个文件。在 AtlHyper 里，从那台机器的菜单选「吊销并拿掉」。已经存下的指标和日志，和别的一样，到期才删。

**在 Mac 上。** 要 Apple 芯片、macOS 13 或更新。命令是同一条，不用选系统。

| | 在 Mac 上 |
|---|---|
| 看得到 | 型号、CPU、内存、这两样是哪些程序在用、磁盘、网卡，那台 Mac 报得出时还有温度，和你点名的日志文件。内存与处理器温度只写数字，不判高低：macOS 平时就高 |
| 收不了 | 系统日志、脚本、Docker 容器、应用的链路。macOS 也没有这几样：每个程序的磁盘读写、内存压力、磁盘忙着和等磁盘的时间、网卡断过几次 |
| 机器上有什么 | 程序在 `/opt/atlhyper-machine`，设置在 `/etc/atlhyper-machine`，数据在 `/var/db/atlhyper-machine` 和 `/var/db/atlhyper-machine-run`，它自己的日志在 `/var/log/atlhyper-machine`。两个 launchd 服务：`atlhyper-machine-agent`、`atlhyper-machine-update`。一个用户 `_atlhyper`，程序用它跑，不能登录 |
| 内存 | launchd 不能像 systemd 那样设上限。程序自己限着，机器页上写着它现在用着多少 |

1. **装。** 把命令粘贴进「终端」，输一次这台 Mac 的密码。最后写 `Done: the AtlHyper Agent is installed` 就好了。
2. macOS 会说添加了后台项目，那就是 Agent：在「登录项」里别关掉它。
3. **更新。** 和 Linux 一样，在机器页点「更新」。
4. **拿掉。** 跑 `sudo sh atlhyper-machine.sh --remove`，再到 AtlHyper 里点「吊销并拿掉」。

日志放在 `/Users/Shared` 下面最省事。macOS 不让后台程序读「文稿」「桌面」「下载」和外接盘。要收那里面的，打开「系统设置 → 隐私与安全性 → 完全磁盘访问权限」，点「+」，按 ⌘⇧G，填 `/opt/atlhyper-machine/bin/atlhyper-agent`。更新以后收不到了，就再加一次。开着「文件保险箱」的 Mac，重启以后要有人解锁，才接着送数据。

**机器上的应用。** 加机器时或以后勾上「应用的链路（OpenTelemetry）」。机器上会开 4318（HTTP）和 4317（gRPC）两个端口收 OpenTelemetry；有一个让人占了，就换成 14318 和 14317，再不行 24318 和 24317，命令和机器页上写着是哪个。只听 127.0.0.1 和 Docker 给这台机器的地址，不对外。应用只要三个环境变量，不用填 AtlHyper 的地址，也不用令牌：

```bash
# 直接跑在机器上
export OTEL_SERVICE_NAME=orders
export OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318
export OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf

# docker run 起的
docker run --add-host=host.docker.internal:host-gateway \
  -e OTEL_SERVICE_NAME=orders \
  -e OTEL_EXPORTER_OTLP_ENDPOINT=http://host.docker.internal:4318 \
  -e OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf \
  your-image
```

```yaml
# Compose 起的
services:
  orders:
    extra_hosts: ["host.docker.internal:host-gateway"]
    environment:
      OTEL_SERVICE_NAME: orders
      OTEL_EXPORTER_OTLP_ENDPOINT: http://host.docker.internal:4318
      OTEL_EXPORTER_OTLP_PROTOCOL: http/protobuf
```

- **容器里连不上的，** 多半是机器上的防火墙挡着。用 ufw 的：`sudo ufw allow proto tcp from 172.16.0.0/12 to 172.17.0.1 port 4317,4318`。
- **看得到什么。** 服务列表、依赖图、链路、错误、日志里都有它，写着跑在哪几台机器上；跑在几台上的是一个服务。它和集群里的服务互相调用，两个方向都连得上。没有 Pod、发布和重启。数谁都看得到；链路和日志的内容要查看者以上，和集群里的服务一样。
- **不会和集群里的混。** 应用不管怎么说自己，机器上的服务和集群里同名的永远是两个。它的命名空间以 `_outside` 开头。
- **收多少。** 每台机器每分钟最多存 5 MB 链路（约 1 万段）、1 MB 指标、1 MB 应用自己送的日志，都按压缩前算；最多 50 个服务。没存下来的有多少，机器页上写着。指标只收应用该有的：请求、数据库连接池、运行时、调大模型的。
- **通知。** 请求失败、变慢，和集群里的一样会发现。机器自己没有数据了，只说机器一件事，不为它上面的服务另外说。

机器不是节点：集群的合计里不算它。节点不用做这些，上面已经有 Agent。

#### 谁在用

节点页和机器页上，列出用 CPU、内存、磁盘最多的是哪几个程序：现在的，或者你在图上指着的那一刻的。这几样出了事件时，事件页上也写出开始那会儿主要是谁。

- **只取名字。** 程序或脚本的名字，和它在哪个服务、哪个容器里跑。命令后面的参数一个字都不取：里面可能有密码。节点上所有的 Pod 合成一行。
- **谁看得到。** 「查看者」以上，见[权限等级](#权限等级)。
- **怎么关。** 默认开着。集群外的机器：在它的页面上点「改收什么」，一分钟内自己换上，不用跑命令。集群的节点：设 `agent.programUsage.enabled=false`。关了之后那里不再读任何程序；已经存下的，和别的指标一样到期才删。

#### 盘的健康

每块盘自己记着它怎样了（SMART）。节点页和机器页上，每块盘那一格写着：

- 固态盘：寿命用掉多少，照现在的写法大约还能用多久，一共写了多少，备用块还剩多少。
- 机械盘：有几个读不出的扇区，开机多久了。
- 两种都有温度。

软 RAID（mdadm）少没少盘、ZFS 的池怎样、内存纠错的次数，机器上有的才出现，不用另外打开。

**要坏了会通知你。** 盘自己说要坏了、已经只能读、读不出的扇区在变多、软 RAID 或 ZFS 的池少了盘、内存有纠不回来的错，都会。寿命用掉 90%，或照现在的写法三个月内到头，也会。第一次看见时就已经这样的，只在页面上标出来，不通知。

- **集群的节点：默认关着。** 设 `agent.diskHealth.enabled=true` 打开，每台节点上多一个 Pod `atlhyper-agent-disks-…`，申请 5m CPU、48 MiB 内存。它是特权容器：盘只回答 root，而 Kubernetes 只让特权容器打开盘。所以它单独一个，Agent 照旧没有特权。它没有 Kubernetes 账号，网络策略不许它连任何地方。它每小时读一次，在节点上写一个文件，由 Agent 去送。
- **集群外的机器：装上就有。** 早先装的，把机器页上给的命令再跑一次。读盘的是另一个 systemd 服务，用 root 跑，每小时一次，读完就结束；它只能读盘，没有网络。不要它时，在那台机器上跑 `sudo systemctl disable --now atlhyper-machine-disks.timer`；以后再跑一次安装的命令，它会又打开。
- **只读，不改盘。** 读型号、大小，和盘自己记着的那些数。不往盘上写，不改盘的设置，不启动自检。序列号不记下来，也不送出去。
- **睡着的机械盘不叫醒。** 上一次读过以后没有人用过的盘，不去碰它。有人用过的，先问它是不是在睡，在睡就等下一次。页面上写着这些数是什么时候读的。
- **有的盘读不到。** 虚拟机的盘，SAS 盘，RAID 卡后面的盘，网络上的盘，Mac 上的盘。接在 USB 上的也不读：有的硬盘盒一问就掉线。是哪一块、为什么，页面上写着。

#### 能看多久

| 什么 | 留多久 |
|------|--------|
| 链路、日志、错误，每分钟的指标 | 7 天（`station.retention`） |
| 每台机器的 CPU、内存、负载、温度、网络、每块盘；每个服务的请求数、失败数、耗时；每个网址的成功率与耗时 | 按小时 90 天，按天 1 年 |

7 天以前的由主控自己存：每小时记一次最低、平均、最高，存在它自己的卷上。不用打开，也没有开关。

- **在哪里看。** 节点、外面的机器、服务的页，最上面的时间选「90 天」或「1 年」。SLO 页最长看 90 天，也能按 30 天或 90 天判：点「改目标」，换滚动窗口。容量预测里，节点内存和分区的图左边接着更早的，预测照旧只用最近 30 天。问 AI「上个月怎么样」也答得出。
- **从装上这一版起慢慢攒。** 装上时把还留着的 7 天补进来，更早的没有，图上写着从哪一天起才有数。没有数的日子空着，不当成 0，也不当成没有问题。
- **看不到的。** 更早的只有每小时、每天的数，看不到是哪一分钟、哪一个请求。每个接口、每个程序、每一行日志也没有更早的。
- **占多少。** 5 台机器、15 个服务、14 个网址存满一年约 17 MB，主控的卷有 1 GiB。备份里有这一份，也跟着大这么多。
- **改不了留多久。** 90 天与 1 年是定死的，到期每小时清一次。`station.retention` 只管 7 天的那一份，而且只在第一次安装时有用。
- **主控停过也不缺。** 再起来时把停着的那几个小时补上，只要没有超过 7 天。

#### 大小

全套申请 1 核 CPU、2.7 GiB 内存，每台节点再加 70m CPU、128 MiB，存储卷共 21 GiB；不装遥测时 0.3 核、192 MiB、1 GiB。加上 `size=small` 时申请 0.23 核、0.7 GiB 内存，每台节点再加 20m CPU、88 MiB；存储卷不变。

| 你的机器 | 选哪一档 | 意思 |
|----------|----------|------|
| 一台或几台 4 到 8 GB 内存的，最多约 500 个 Pod、几十个服务 | `--set size=small` | 全装在一台机器上时，加起来最多用到 2.8 GiB |
| 跑 Station 的那台有 16 GB 以上，最多 3,000 个 Pod | 默认的 | 光 Station 就最多可以用到 11.5 GiB，几乎都是给 ClickHouse 与采集器的 |
| Pod 更多 | 默认的，再调高上限 | 看下面第二张表 |

2 GB 的机器太小。在模拟的集群上，120 个 Pod、20 个服务在发链路时，主控最多用到 87 MB，`station` 容器 43 MB；500 个 Pod、50 个服务时是 90 与 107 MB。ClickHouse 与采集器还没有在这么小的机器上量过。`size=small` 只换你没有改过的那几项，`--set size=` 换回默认的。

实际用多少要看应用发多少数据。在一个 4 台节点、约 180 个 Pod 的集群上，刚装好、还没有应用发数据时，各程序占的内存是：主控 38 MiB（那时网页还不由它给，现在约多 4 MiB）、Station 306 MiB、每个 Agent 42 MiB。后来接上 9 个应用服务，用 `kubectl top`（它把缓存的文件也算进去）看过一次：Station 约 620 MiB（`station` 56、`collector` 194、`clickhouse` 373），每个 Agent 50 到 70 MiB，其中还收着一个命名空间的容器日志。这些只是大概的数：Agent 读 kubelet 是在那之后才加的，估计每个再多 10 MiB。转交应用的数据，Agent 花得不多：每秒 5000 个 span，约用一个 CPU 核的 5%，一共 90 MiB 内存，在一台机器上量过一次。每秒几千个 span 时调高 `station.clickhouse.resources` 与 `station.collector.resources`。

多大的集群给 `station` 容器与主控多少内存：

| 集群里的 Pod 数 | `station.resources.limits.memory` | `master.resources.limits.memory` | 量到的 |
|-----------------|---------------------------------|--------------------------------------|--------|
| 3000 以内 | `512Mi`（默认） | `512Mi`（默认） | 3000 个 Pod 时，`station` 容器给 384 MiB、主控给 512 MiB 撑得住 |
| 6000 | `1Gi` | `1Gi` | 不设上限时 `station` 容器最高用到 944 MB；主控给 512 MiB 撑得住，但几乎没有余量 |
| 10000 | `2Gi` | `1Gi` | 给 1 GiB 时 `station` 容器被系统终止；不设上限时它最高用到 1574 MB，主控 795 MB |

用 v3 在模拟的集群上量的（`station` 容器里的程序在 v3 里就是 Agent），没有接遥测，每一档跑一两分钟。接了遥测它会用得更多，多多少没有量过，留些余量。`GOMEMLIMIT` 按上限的九成设，改了上限会跟着变。

#### 权限与端口

**Station 能做什么。** 它能读它展示的所有对象，包括 Secret 的内容；默认还能重启、扩缩容、修改工作负载，删 Pod，封锁节点。`station.rbac.readOnly=true` 去掉改动的权限，`station.rbac.readSecrets=false` 去掉读 Secret 的权限。权限是给整个 Pod 的：里面的 Collector 有同样的权限，ClickHouse 没有。Agent 有一个自己的账号，只能读 kubelet 的用量，别的什么都读不了；令牌只给它的 Collector，而且只连自己那台节点的 kubelet。

**主控能让外面的机器做什么。** 收什么由主控说：系统日志、容器、日志文件、应用的数据，但只在安装时给过的权限里。日志文件只给得到在那台机器上跑命令时点名的：Agent 拿一份只有 root 改得了的名单来比，主控被人控制了，也不能让它读别的文件。选了容器的，是所有容器的日志；选了系统日志的，是整个系统日志。另外能叫机器把 AtlHyper Agent 换成更新的一版。除此以外什么都不能：没有办法下发命令，也不能让机器跑别的程序。换程序的是机器上另一个服务，它是 root，平时不跑，没有网络，不收任何参数。它只认签名：公钥编在程序里，私钥只在我们发布用的流水线里。它把下载好的程序先拷到只有 root 写得了的地方，再核对拷好的那一份；没有签名的、改过的、不是给这种机器的、不比装着的新的，都不换。所以主控被人控制了，或者机器上那个没有特权的服务被人控制了，最多也只能让机器换成我们发布过的、更新的一版。不想要这一条，装的时候在命令后面加上 `--no-remote-updates`：那个服务就不装，以后只能在机器上跑命令更新；再加 `--remote-updates` 跑一次就重新打开。**安装脚本**也来自主控，用 root 跑。第一次装的时候，机器上还没有东西能核对它，那一刻你是信任主控的。装好以后再跑一次，用 `sudo /opt/atlhyper-machine/bin/atlhyper-agent update`：装着的程序去拿脚本，核对同样的签名，对得上、又不比装着的程序旧才跑。脚本里写着几种程序的校验和，所以它下载的程序也跟着核对了。有三种情况页面给的是下载脚本的那条，和第一次一样什么都不核对：主控带着的脚本没有签名（比如自己构建的镜像），或比那台机器上的程序旧；机器上的程序太早，还没有这个本事，或不认得签脚本的那把钥匙；换新令牌的时候。一台平时给短的那条的机器，忽然改给下载的那条，先弄清楚为什么再跑。

**哪些地方连得到。** 主控给网页与接口的端口（8080）集群里的任何 Pod 都能连，对外提供之后外面也能连；看得到什么、能做什么由登录的人决定。[外面的机器](#接外面的机器)也从这个端口的 `/ingest` 送指标和日志，每台一枚令牌，别的什么都做不了。应用发的数据交给 Agent，见下面。网络策略只让 Station 连它收上报的端口（8081）；Station 只开着接收遥测数据的两个端口（4317 与 4318），集群里的任何 Pod 都能连，不用登录。要集群的网络插件执行 NetworkPolicy 才生效。

**ClickHouse** 没有密码，只在 Station 的 Pod 里面听。谁能对这个 Pod 执行 `kubectl exec`，谁就能读到全部链路、日志和指标。

**Agent** 用节点的网络。它的两个端口只听节点的本机地址（19133、19888、19317、19318）。收应用数据的两个（19317、19318）听在节点的地址上，同一个网络里的机器都可以来连，而网络策略管不到它们，所以由 Agent 自己看每条连接是从哪来的：只放这台节点自己和它上面的 Pod 进来，不用登录；别处来的，包括别的节点，一个字节都不读就断开。端口用 `agent.ports` 改，设成 `agent.applications.route=station` 就不开这两个。

节点的 `/proc`、`/sys` 与文件系统以只读方式挂给它，它不用 root 跑。[收容器日志](#收容器的日志)时它要加入 root 组，因为日志文件归这个组。Agent 起来时先把自己关在用不到的地方外面（Landlock，Linux 5.13 起自带）：节点上它只读得到 `/proc`、`/sys` 与容器的日志，别的文件一个都读不到，就算程序被人控制了也一样。关上了没有，它的第一行日志里说。内核没有这一层的照旧跑；这时收着容器日志的话，节点上别的、这个组能读的文件它也读得到。设 `agent.nodeExporter.enabled=false`、改用自己的 node_exporter 时，节点的文件系统完全不挂。

打开[盘的健康](#盘的健康)时，每台节点上另有一个特权容器，和 Agent 分开。Agent 只多读它写下的那一个文件。

#### 把 AtlHyper 自己的数据放在你的 MySQL 或 TiDB 里

账号、设置、事件、报告默认存在主控那块卷上的一个 SQLite 文件里，什么都不用准备，多数情况用它就够。你已经有一套在维护、在备份的 MySQL 或 TiDB 时，可以放进去。链路、日志、指标不在这里面，它们始终在 ClickHouse 里。

在 MySQL 8.4 与 TiDB 8.5 上测过，别的版本没有测过。

**1. 建库与账号。** 库由你建，表由 AtlHyper 建，所以这个账号要能在这个库里建表、改表、删表：

```sql
CREATE DATABASE atlhyper;
CREATE USER 'atlhyper'@'%' IDENTIFIED BY '<密码>';
GRANT ALL ON atlhyper.* TO 'atlhyper'@'%';
```

用 TiDB 的，**在第一次启动 AtlHyper 之前**用管理员账号再执行一句：

```sql
SET GLOBAL tidb_enable_check_constraint = ON;
```

TiDB 默认不理会「这一列只能是这几种值」一类的约束：建表时写的会被丢掉，之后再打开也补不回来。不打开也能用，只是少一层核对，启动日志里会提醒。

**2. 把连接地址放进一个 Secret**，和 AtlHyper 在同一个命名空间，键名是 `MASTER_DB_DSN`：

```bash
kubectl create namespace atlhyper
kubectl -n atlhyper create secret generic atlhyper-database \
  --from-literal='MASTER_DB_DSN=atlhyper:<密码>@tcp(<地址>:3306)/atlhyper'
```

TiDB 的端口通常是 4000。地址里有密码，不要写进 values 文件。

**3. 安装时选它：**

```bash
helm install atlhyper ./deploy/helm/atlhyper \
  --namespace atlhyper \
  --set clusterId=my-cluster \
  --set master.database.type=mysql \
  --set master.database.existingSecret=atlhyper-database
```

TiDB 也写 `mysql`。这时主控没有自己的卷，`master.persistence` 不起作用。

装好之后：

- **备份归你。** 用那个数据库自己的办法，如 `mysqldump`。AtlHyper 的 `backup`、`restore` 命令只管 SQLite，在这里会拒绝。除了库，还要留好 `MASTER_ENCRYPTION_KEY`：没有它，库里存着的凭证解不开。
- **升级之前先备份。** 新版本启动时自动升级表结构，不会替你留一份，只在日志里提醒一句。
- **时限。** 服务端 30 秒没有回话，这一句就算失败。网络慢的在地址后面自己写，如 `…/atlhyper?readTimeout=60s&writeTimeout=60s`。升级表结构不限时。
- **改了 Secret**（如换密码）要重启主控才生效：`kubectl -n atlhyper rollout restart deployment/atlhyper-controller`。
- **仍然只能跑一个主控。** 各集群最新的状态在它的内存里，换成 MySQL 也一样。
- `reset-password` 照常能用。

**从 SQLite 换过来**：不会搬数据。改了之后主控从空的库开始，账号、设置、事件都要重来。原来的卷不会删：把 `master.database.type` 改回 `sqlite`、清空 `existingSecret` 就又用回原来那一份。反过来也一样。

#### 备份

每次升级之前都做一次。主库在[自己的 MySQL 或 TiDB](#把-atlhyper-自己的数据放在你的-mysql-或-tidb-里) 里的，这几条命令会拒绝：用那个数据库自己的办法备份。

```bash
kubectl -n atlhyper exec deployment/atlhyper-controller -- ./atlhyper-controller backup /app/data/backups/<name>
kubectl -n atlhyper exec deployment/atlhyper-controller -- tar czf - -C /app/data/backups <name> > atlhyper-<name>.tar.gz
kubectl -n atlhyper get secret atlhyper-secrets -o yaml > atlhyper-secrets.yaml
```

主控照常运行。备份里有用户、设置、事件、审计和[按小时、按天的历史](#能看多久)，没有 ClickHouse 里的遥测数据。它写在主控自己的卷上，第二条命令拷一份到你的机器：卷没了，上面的备份也一起没。不要写到 `/tmp`，换 Pod 时那里会清空。密钥不在备份里，没有它存着的凭据解不开；第三条命令把密钥存成一个能直接读出来的文件，要妥善保管。旧的备份不会自动删，`<name>` 每次要用新的。

#### 升级

从 v3 升级的，先看[从 v3 升级](#从-v3-升级)。

```bash
git pull
helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values
```

换了版本，应用发数据的地址不变。要把 `agent.applications.route` 从 `station` 换成 `agent`、中间又不断，分两步：先设成 `prepare`，等 `kubectl -n atlhyper rollout status daemonset atlhyper-agent` 说好了，再设成 `agent`。第一步把每台节点上的端口开好，第二步只动那个 Service。一步换过去也行，只是一台节点上的 Agent 换好之前，那台上的应用送不出去。换回 `station` 只要一步。

`git pull` 之后，安装包用的就是新版本。自己设过 `image.tag` 的会原样保留：加上 `--set image.tag=<new-tag>`，或用 `--set image.tag=` 改回安装包的版本。

**Station 重启的那一会儿，Agent 装得下就不丢。** 升级一般都会让 Station 重启。在一个 4 台节点的集群上删掉它的 Pod、让它换到另一台节点重新起来，断了约 13 秒；镜像要现拉时会更久。节点与 Pod 的指标由 Agent 攒在内存里，最多 15 分钟，之后补发。应用发的也由它攒着：内存上限是默认的 512 MiB 时，每台节点约 5 万条 span，`size=small` 时少一些；装满了就要靠 SDK 重发。收容器日志的，日志在节点的文件里等着。

**Agent 重启的那几秒**，它那台节点上的应用送不出去，到不到得了要看 SDK 会不会重发。Station 不在的时候 Agent 又重启了的话，它攒着的就没了。

**ClickHouse 写不进去的时候**，比如卷满了，Station 把收到的先放在内存里，一直重试，最多一天。队列满了就不再收，发送方要自己重发：节点与 Pod 的指标由 Agent 攒着，最多 15 分钟；容器日志在节点的文件里等着；应用发的由 Agent 攒着，装满之后看 SDK 重发多久。SDK 在后台发，应用的请求不会因此变慢，只是停掉应用时可能多等几秒。网页顶上「数据有多新」那里看得到数据从什么时候起没有了；ClickHouse 恢复之后，还看得到最近一天丢了多少。

**主控重启的那一会儿网页打不开。** 它的数据库只允许一个主控，所以先停旧的、再起新的。已经打开的页面会写明连不上，连上之后自己接着用。

**不会变的。** 密钥与存储卷：安装包会读回现有的 Secret，读不到时渲染失败，不会生成新的。这几项第一次装完就不能改：安装名（存储卷与 Secret 用它起名）、`clusterId`、`admin.username`、`station.retention`、存储卷的 StorageClass。

**改数据库之前先留一份备份。** 新版本要改表结构时，主控先往自己的卷里写一份备份，`/app/data/before-upgrade-v<旧的表结构版本>-<时刻>`，7 天之内的都留着，更早的只留到一共两份，[还原备份](#还原备份)认得它。放不下时先删更早的几份（最近的一份不删）；还是放不下，主控既不改库也不启动，报错里写明要多少空间。它不能代替你自己的[备份](#备份)：卷没了它也没了。

**用过 MCP 入口的**，它换了地方：不再有单独的端口（`MASTER_MCP_PORT`），也不再用外部的授权服务器（`MASTER_MCP_OAUTH_*`）。这几个变量不再起作用，还填着时主控的日志里会说一句。设 `MASTER_MCP_ENABLED=true` 与 `MASTER_PUBLIC_URL`，把客户端里的地址改成 `<MASTER_PUBLIC_URL>/mcp`。为原来的端口建的 Service、路由、域名可以去掉。以前经授权服务器连着的人要重新连一次，见[连接 Claude](#连接-claudemcp)；服务账号的令牌照旧能用。

**用 OpenID Connect 登录的**，有 `MASTER_OIDC_PROVIDER_ID` 的版本换了重定向 URI。升级之前先在那边加上新的，并设好 `MASTER_PUBLIC_URL`，做法见[用外部账号登录](#用外部账号登录)；两样没弄对之前，这种登录用不了，或主控起不来。`MASTER_OIDC_REDIRECT_URL` 与 `MASTER_OIDC_COOKIE_SECURE` 不再使用。issuer 没变的，以前的账号照旧认得出来，都在[成员名单](#成员与密码)里。预先批准过的邮箱也在；升级时还在等批准的不在，要把他们的邮箱加进去。几个账号同一个邮箱的，只有一个留得住它：外部账号先于用密码的，再看谁最近登录过。`MASTER_OIDC_ALLOWED_EMAILS` 与 `MASTER_OIDC_ALLOWED_DOMAINS` 不再起作用，谁能进来只看名单。

**以前用账号名和密码登录的**，[成员名单](#成员与密码)之前建的账号照旧这样登录。那时给他们填的邮箱没有人核对过，所以先不能拿来登录、收验证码：配好发信之后，各人在 **我的账号** 里确认一次，或换一个。谁还没确认，**设置 → 成员** 看得到。

**加大存储卷。** StorageClass 允许时可以加大，不能缩小。主控的那个卷是 `master.persistence.size`。

```bash
kubectl get storageclass    # ALLOWVOLUMEEXPANSION 要是 true
helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values \
  --set station.clickhouse.persistence.size=40Gi
```

**换令牌。** 在**设置 → 集群**里给集群换了令牌之后，把它写进 Secret 并重启 Station。`helm rollback` 会连 Secret 一起退回那一版：退到换令牌之前的，要把新令牌再写一次。

```bash
kubectl -n atlhyper patch secret atlhyper-secrets -p '{"stringData":{"AGENT_MASTER_TOKEN":"<new-token>"}}'
kubectl -n atlhyper rollout restart statefulset/atlhyper-station
```

#### 从 v3 升级

在 v3 里，每个集群一个 Agent，做的是现在 Station 做的事；Collector、ClickHouse、node_exporter 各自是单独的 Pod。升级会把它们换成一个 Station，加上每台节点一个的 Agent；Agent 用自己的账号向本机的 kubelet 读各个 Pod 用了多少。

- **保留的：** 用户、设置、事件、审计。应用发数据的地址没变，应用不用改。
- **从空的开始的：** 链路、日志、指标，以及页面从它们算出来的东西，如 SLO 的历史。旧的卷不会被删，也不再使用；想接着用，见第 4 步。用外部 ClickHouse 的，这一条没有变化。
- **没有了的：** `atlhyper-clickhouse` 与 `atlhyper-node-exporter` 两个 Service，以及节点上的 9100 端口。你自己有别的东西在读它们（如 Grafana、Prometheus）时，先给它换一个来源。`atlhyper-web` 这个 Service 也没有了：网页现在由主控给，在 `atlhyper-controller` 的 8080 端口。安装包建的 Ingress 或 HTTPRoute 会自己跟过去；你自己建的要改到那里。
- **要你改的：** 用 OpenID Connect 登录的，重定向 URI 换了，见[升级](#升级)。

**1. 看集群行不行。** 要 Kubernetes 1.29 或更新，还要放得下第二个遥测数据卷（默认 20 GiB）。

**2. 备份**，做法见[备份](#备份)。没有备份就退不回 v3。

**3. 把你的设置存成文件，改好。**

```bash
helm get values atlhyper --namespace atlhyper -o yaml > my-values.yaml
```

去掉 `image.tag` 和每一个 `imageTag`：Station 的镜像没有 v3 的标签。再把改了名字的设置换成新名字：

| v3 | v4 |
|----|----|
| `controller.*` | `master.*` |
| `agent.*` | `station.*` |
| `collector.*` | `station.collector.*` |
| `collector.scrape.kubelet` | `agent.kubelet.enabled`：现在由每台节点上的 Agent 各自读本机的 kubelet |
| `clickhouse.*` | `station.clickhouse.*` |
| `clickhouse.retention` | `station.retention` |
| `clickhouse.nodeSelector`、`clickhouse.tolerations`、`clickhouse.affinity` | `station.nodeSelector`、`station.tolerations`、`station.affinity` |
| `collector.nodeSelector`、`collector.tolerations`、`collector.affinity` | `station.nodeSelector`、`station.tolerations`、`station.affinity` |
| `nodeExporter.*` | `agent.nodeExporter.*` |
| `collector.image` | `none`：Collector 在 Station 的镜像里，少拉一个镜像。装过 v3 之后的版本、设过 `station.collector.image` 的也去掉，还写着时升级会停下来说明 |
| `nodeExporter.image`、`nodeExporter.resources` | `none`：Agent 只有一个容器，自己读节点；它的上限写在 agent.collector.resources 下面 |
| `nodeExporter.existingService.namespace`、`nodeExporter.existingService.name` | `agent.nodeExporter.existingAddress`：以前写 Service，现在写地址，见[上面](#用已有的-node_exporter) |
| `web` 与它下面的全部 | `none`：网页是主控的一部分了，这几项不用写 |

Collector、ClickHouse 和以前的 Agent 现在在同一个 Pod 里，所以它们只有一份 `nodeSelector`。其余的设置名字不变。漏改了也不要紧：升级会在动集群之前停下，把每个旧名字和它的新名字列出来。

**4. 只有想保留旧的链路、日志、指标时才做：** 在文件里加上下面几行，并停掉旧的 ClickHouse，免得两个同时打开同一个卷。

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

**5. 升级。**

```bash
git pull
helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-values -f my-values.yaml
kubectl -n atlhyper get pods --watch
```

Station 就绪之前收不到遥测数据。以后再升级，还是用[升级](#升级)里那条短的命令。

**6. 删掉旧的卷**，要等你确定既不需要里面的数据、也不会退回 v3 了。删了就找不回来。第 4 步里接着用了它的，跳过这一步。

```bash
kubectl -n atlhyper delete pvc data-atlhyper-clickhouse-0
```

**用 Argo CD 的**，在 Application 里改设置，同步时要带上清理（prune），否则 v3 的 Agent 还在跑，和 Station 一起上报。想保留旧的卷，先标上不要清理：

```bash
kubectl -n atlhyper annotate pvc data-atlhyper-clickhouse-0 argocd.argoproj.io/sync-options=Prune=false
```

**退回 v3。** v4 升级过的库，v3 的主控不肯启动，所以要还原第 2 步的备份：照[还原备份](#还原备份)做，把最后一条命令换成下面两条。备份之后新记下的（事件、设置、用户）就没有了。旧的卷还在的话，v3 又读得到里面的链路、日志、指标；升级之后 Station 收到的留在 `atlhyper-station-data` 这个卷里，v3 不用它。

```bash
helm history atlhyper --namespace atlhyper                # 看 APP VERSION，找最后一个 v3 的版本号
helm rollback atlhyper <revision> --namespace atlhyper
```

#### 还原备份

```bash
kubectl -n atlhyper scale deployment/atlhyper-controller --replicas=0    # 主控要先停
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
kubectl -n atlhyper logs atlhyper-restore    # 做没做成写在这里
kubectl -n atlhyper delete pod atlhyper-restore
kubectl -n atlhyper scale deployment/atlhyper-controller --replicas=1    # 要退回旧版本时，这一步换成 helm rollback
```

原来的库挪到 `/app/data/before-restore-<时刻>`，确认没问题后可以删。新版本升级过表结构的库，旧版本不肯启动，这种情况只跑 `helm rollback` 不够，要先还原升级前的备份。备份那时还没结束的改动方案，隔得太久的不会自动接着做，标出来等人核实。由自动同步的 Argo CD 应用管理时，还原期间先暂停同步，否则它会把主控又开起来。备份只留在集群外时，停主控之前先放回卷上：

```bash
kubectl -n atlhyper exec -i deployment/atlhyper-controller -- sh -c 'mkdir -p /app/data/backups && tar xzf - -C /app/data/backups' < atlhyper-<name>.tar.gz
```

#### Argo CD 等只渲染安装包的工具

它们读不到现有的 Secret，必须给 `secrets.existingSecret`。先建一次：

```bash
kubectl -n atlhyper create secret generic atlhyper-keys \
  --from-literal=MASTER_ADMIN_PASSWORD="$(openssl rand -hex 12)" \
  --from-literal=MASTER_JWT_SECRET="$(openssl rand -hex 32)" \
  --from-literal=MASTER_ENCRYPTION_KEY="$(openssl rand -hex 32)" \
  --from-literal=AGENT_MASTER_TOKEN="atlk_$(openssl rand -hex 32)"
```

安装包看不到你自己的 Secret 里是什么，改了它 Pod 仍用旧值。改完要自己重启：

```bash
kubectl -n atlhyper rollout restart deployment,statefulset -l app.kubernetes.io/instance=atlhyper
```

#### 同一个集群装第二套

比如想在正在用的这一套旁边试一个新版本。给它单独的命名空间和 `clusterId`，Agent 的端口也要换：一台节点上，同一个端口只能给一个 Pod 用，不换的话第二套的 Agent 会一直停在 `Pending`。

```bash
helm install atlhyper ./deploy/helm/atlhyper \
  --namespace atlhyper-two --create-namespace \
  --set clusterId=my-cluster-two \
  --set agent.ports.health=19233 \
  --set agent.ports.selfMetrics=19988 \
  --set agent.ports.applicationsGrpc=19417 \
  --set agent.ports.applicationsHttp=19418
```

两套各跑各的：主控、用户、密钥、数据都是分开的，看到的都是整个集群。第二套要再占一份[大小](#大小)里写的资源，而且只收得到发给它自己地址的遥测数据：`http://atlhyper-otel-collector.atlhyper-two.svc:4317`。用外接的 ClickHouse 时，两套的 `station.clickhouse.database` 也要不同。

#### 出了问题看哪里

先看 Pod，再看不正常的那一个的日志：

```bash
kubectl -n atlhyper get pods -o wide
kubectl -n atlhyper describe pod <pod>                           # 为什么起不来
kubectl -n atlhyper logs atlhyper-station-0 -c station           # 读 Kubernetes、向主控上报
kubectl -n atlhyper logs atlhyper-station-0 -c collector         # 接收与写入遥测数据
kubectl -n atlhyper logs atlhyper-station-0 -c clickhouse
kubectl -n atlhyper logs <agent-pod>                             # 节点指标、容器日志
kubectl -n atlhyper logs deployment/atlhyper-controller
```

| 看到的 | 去哪里看 |
|--------|----------|
| 整个集群显示离线 | 看 Station：`station` 的日志。它的 Pod 根本起不来时，`describe` 里写着原因，比如卷挂不上 |
| 资源看得到，链路、日志、指标那几处写着连不上数据源（ClickHouse） | 看 Station 里的 ClickHouse。Pod 的状态是 `Init:2/3` 时 ClickHouse 正在起，`Init:CrashLoopBackOff` 是起不来，比如卷满了：见[升级](#升级)里的「加大存储卷」。状态是 `Running`、就绪 `2/3` 时，看 `collector` 的日志 |
| Station 的 Pod 一直是 `Init:CrashLoopBackOff`，`check-clickhouse-cpu` 的日志里写着 AVX2 | 那台机器的 CPU 对你设的 ClickHouse 镜像来说太旧。官方镜像从 26.6 起要 AVX2，2013 年以前的处理器与不少小主机用的（Celeron、Atom）没有。默认的 24.8 不要它；不要它的最新一个长期支持版是 26.3：`--set station.clickhouse.image=docker.io/clickhouse/clickhouse-server:26.3`。更新的版本没有给这种机器的官方镜像，只有单独下载的程序。这期间 AtlHyper 别的部分照常工作 |
| 某个应用没有链路、日志或指标 | 先看应用发到哪个地址，再看 Station 里 `collector` 的日志 |
| 某台节点没有指标，或没有容器日志 | 看那台节点上的 Agent。`Pending`，并且 `describe` 里有 “didn't have free ports”：那台节点上有别的 Pod 占了它的端口（19133、19888），用 `agent.ports` 换成别的，写法见[装第二套](#同一个集群装第二套)。反复重启：看它的日志 |
| 应用在发，却什么都没收到 | 看应用那台节点上的 Agent 的日志。有一行带着 `agent.applications.route=station` 与那个 Pod 的地址：它认不出这个集群的网络，见[上面](#接上应用)。日志里什么都没有、应用报超时：那台节点上没有 Agent，或被网络策略挡住了 |
| 节点有指标，上面的 Pod 用了多少却没有 | 看 Agent 里 `collector` 的日志，找带 `kubeletstats` 的行。kubelet 要认服务账号的令牌（默认就认），并且听在 `agent.kubelet.port` 上 |
| 有一段时间没有数据，或「数据有多新」说丢过数据 | ClickHouse 那时写不进去，或 Station 重启过。看 Station 里 `clickhouse` 的日志、它的卷用了多少，见[升级](#升级) |
| 看不到某个存储卷用了多少 | hostPath 的卷是节点磁盘上的一个目录，没有自己的大小，Kubernetes 不报它的用量；自己装的 local-path 默认建的也是这种。改看那台节点的磁盘。k3s 自带的 local-path 有数，但那是整块盘用了多少，不是这一个卷用了多少；AtlHyper 把它算在那块盘上，不单独列 |
| SLO 页是空的 | 「环境体检」写着认出了哪种入口、缺什么；见[入口的请求](#入口的请求) |

**Station 所在的节点坏了。** Station 带着一个同一时间只能给一台节点用的卷。节点断电或断网时，Kubernetes 不知道 Station 是不是还在那边跑，所以不会在别处再起一个。在节点恢复或有人处理之前，这个集群显示离线，也收不到遥测数据。

```bash
kubectl -n atlhyper get pod atlhyper-station-0 -o wide    # NODE 是它所在的节点；过几分钟后一直停在 Terminating
kubectl get nodes                                         # 那台节点是 NotReady
```

节点恢复了，Station 自己会接着跑。恢复不了时，先确认那台机器真的关机了：ClickHouse 要是还在那边跑，可能弄坏数据。然后告诉 Kubernetes 这台节点停用了，它会清掉那台节点上的 Pod、放开它们的卷，Station 就在别的节点上起来：

```bash
kubectl taint nodes <node> node.kubernetes.io/out-of-service=nodeshutdown:NoExecute
kubectl taint nodes <node> node.kubernetes.io/out-of-service-                          # 以后节点修好了再执行
```

前提是别的节点也够得着这个存储。卷在坏掉的节点自己的磁盘上时搬不走：把节点修好，或者删掉 `atlhyper-station-data` 这个存储卷申请（PVC），再执行一次升级的命令，从空的开始。

#### 卸载

```bash
helm uninstall atlhyper --namespace atlhyper
```

数据库、遥测数据和密钥会留下：用同一个名字再装，接着用。要连它们一起删（v3 留下的卷如果还在，也会一起删）：

```bash
kubectl -n atlhyper delete pvc,secret -l app.kubernetes.io/instance=atlhyper
```

收过容器日志的，每台节点上会留下一个很小的目录 `/var/lib/atlhyper-agent`，到节点上删掉。集群里还有第二套时，只删这一套的那部分：`/var/lib/atlhyper-agent/<命名空间>_<安装名>`。打开过[盘的健康](#盘的健康)的，`/var/lib/atlhyper-disks` 也一样。

### 从源码运行的前置条件

- Go 1.26（见 `go.mod`）
- Node.js 24
- 运行 Station 的 Kubernetes 集群
- 可选：写入 ClickHouse 的 OpenTelemetry Collector。没有它时 Station 以纯 Kubernetes 模式运行（资源、事件、变更和操作可用；链路、日志、指标和 SLO 的页面写明没有装遥测）。

### 快速开始（开发）

以下命令都在仓库根目录执行。

**1. 启动 Master**
```bash
export MASTER_ADMIN_USERNAME=admin
export MASTER_ADMIN_PASSWORD=$(openssl rand -base64 16)
export MASTER_JWT_SECRET=$(openssl rand -base64 32)
export MASTER_ENCRYPTION_KEY=$(openssl rand -base64 48)

go run ./cmd/atlhyper_master
# 接口: :8080, Station 入口: :8081
# SQLite 文件: data/master.db
```

**2. 启动网页界面**，改了代码马上看得到。它把 `/api` 转给本机的主控（8080 端口，或 `MASTER_GATEWAY_PORT`）。
```bash
cd atlhyper_web
npm ci --legacy-peer-deps
npm run dev
# 打开 http://localhost:3000
```

**3. 登记集群并启动 Station**

以管理员登录，打开 **设置 → 集群**，登记集群 ID 并签发令牌（令牌只显示一次）。没有令牌时 Station 不会启动。
```bash
export AGENT_MASTER_URL=http://localhost:8081
export AGENT_MASTER_TOKEN=<issued-token>
export AGENT_CLUSTER_ID=my-cluster          # 必须与登记的集群 ID 一致
export AGENT_KUBECONFIG=$HOME/.kube/config  # 在集群内运行时省略
# 可选: export AGENT_CLICKHOUSE_ENDPOINT=clickhouse://localhost:9000

go run ./cmd/atlhyper_station
```

### 自带网页的主控

镜像里就是它。不加 `-tags webui` 时主控没有网页，浏览器里会写明，接口照常可用。

```bash
(cd atlhyper_web && npm ci --legacy-peer-deps && npm run build)
go build -tags webui -o atlhyper-controller ./cmd/atlhyper_master
```

### 网页测试

```bash
cd atlhyper_web
npm test                                       # 单元测试
npm run test:e2e:browser                       # 只需一次：下载无界面的浏览器
npm run test:e2e                               # 先编出带网页的主控，再把每一页打开检查一遍；接口是假的
```

### 容器镜像

Dockerfile 在 `deploy/docker/`，在仓库根目录构建：

```bash
docker build -f deploy/docker/Dockerfile.controller -t atlhyper-controller .   # 主控，带着网页
docker build -f deploy/docker/Dockerfile.station    -t atlhyper-station .
```

Agent 没有自己的镜像：它是 Station 镜像里的另一个程序（`atlhyper-agent`），升级时换这一个镜像，两边一起换。Station 的 Collector 也在这个镜像里（`atlhyper-station collect`），单独一个容器：吃内存的是它，它出事时 Station 照样上报。它用官方 OpenTelemetry Collector 的库编成，建的表与官方的一样。

同一时间只能运行一个 Master 副本，用自己的 MySQL 或 TiDB 时也一样：各集群最新的状态与指令队列在它的内存里。默认的库是单个 SQLite 文件，在 Master 镜像里是 `/app/data/master.db`：给 `/app/data` 挂持久卷，否则换容器后数据不会留下（启动日志会写明）。

Master 以用户 10001（组 10001）运行，这个卷要让它写得进；以前的镜像用 root 运行，它们写过的卷归 root。在 Kubernetes 里给 Pod 的 `securityContext` 设 `fsGroup: 10001`。不理会 `fsGroup` 的存储（hostPath 等）和 docker 的绑定挂载，先停掉 Master，再到放数据的机器上 `chown -R 10001:10001 <目录>`。写不进库时 Master 不启动，报错里写明是哪个文件、归谁、怎么办。安装包自己会设 `fsGroup`。

### 配置参考

下表没有列出的默认值（各种上限、保留期、超时）见 `atlhyper_master/self/config/types.go` 和 `atlhyper_station/config/types.go`。

#### Master

| 变量 | 必填 | 默认值 | 说明 |
|------|------|--------|------|
| `MASTER_ADMIN_USERNAME` | 是 | - | 第一个管理员的用户名，启动时还没有进得来的管理员才创建。3–32 个小写字母、数字和 `. _ -`，以字母或数字开头；不合时这次启动失败 |
| `MASTER_ADMIN_PASSWORD` | 是 | - | 这个管理员的密码，只在建账号时用。至少 12 个字符，不能是太常见的密码，否则这次启动失败。已经有管理员之后，这两项都不再用：把第一个管理员删掉，下次启动也不会回来。见[成员与密码](#成员与密码) |
| `MASTER_JWT_SECRET` | 是 | - | 网页会话的签名密钥，至少 32 字节 |
| `MASTER_ENCRYPTION_KEY` | 是 | - | 加密库中凭据（模型 API Key、通知设置）的密钥，至少 32 字节。库里存着用它加密的校验值：密钥与库对不上时启动失败。备份库时把密钥另外保存好 |
| `MASTER_ENCRYPTION_PREVIOUS_KEYS` | 否 | - | 逗号分隔的旧密钥，只在轮换 `MASTER_ENCRYPTION_KEY` 时用于解密；启动时用当前密钥重新加密。换完之后把旧密钥留一天：拿掉它，之前给出去的设密码地址就不能用了 |
| `MASTER_ENCRYPTION_DISCARD_UNDECRYPTABLE` | 否 | - | 只在加密密钥丢了时用，平时不设。见[加密密钥丢了](#加密密钥丢了) |
| `MASTER_GATEWAY_PORT` | 否 | `8080` | Web/API 端口 |
| `MASTER_AGENTSDK_PORT` | 否 | `8081` | Station 连接用的端口 |
| `MASTER_DB_TYPE` | 否 | `sqlite` | `sqlite`，或 `mysql`（自己的 MySQL 或 TiDB） |
| `MASTER_DB_DSN` | 选 `mysql` 时必填 | - | 数据库的连接地址，`user:password@tcp(host:3306)/name`。里面有密码，从 Secret 引用 |
| `MASTER_DB_PATH` | 否 | `data/master.db` | 只用于 `sqlite`。SQLite 文件，相对工作目录（镜像里是 `/app/data/master.db`）；复发日志库 `incident-journal.db` 在同一目录 |
| `MASTER_PUBLIC_URL` | 否 | - | 用户访问 AtlHyper 的地址（如 `https://atlhyper.example.com`），用于在通知里附上事件链接、在寄给成员的信里写明是哪一个 AtlHyper，以及算出[外部登录](#用外部账号登录)的重定向 URI 和 [MCP 入口](#连接-claudemcp)的地址，也写进接[外面的机器](#接外面的机器)的命令里 |
| `MASTER_TIMEZONE` | 否 | `UTC` | 通知里显示时间用的 IANA 时区；存储和接口一律用 UTC |
| `MASTER_GATEWAY_CLIENT_IP_HEADER` | 否 | - | 最外层入口（如 CDN）写入真实客户端地址的头名。为空时取 TCP 对端地址。不要用 `X-Forwarded-For`，客户端可以伪造。不设时连续输错只锁账号、不锁来源地址，而且下面按地址算的请求限制由经同一个代理进来的所有人共用 |
| `MASTER_GATEWAY_RATE_LIMIT_PER_MINUTE`、`MASTER_GATEWAY_LOGIN_RATE_LIMIT_PER_MINUTE`、`MASTER_GATEWAY_MAX_BODY_KB` | 否 | `3000`、`20`、见配置 | Web API 的请求限制。前两项按客户端地址算，IPv6 一段 /64 算一个地址。登录超过限制时，密码对也要等这一分钟过去。没设 `MASTER_GATEWAY_CLIENT_IP_HEADER` 时，同一个代理后面的所有人共用这两个数：登录合计一分钟 20 次 |
| `MASTER_SESSION_ACCESS_TTL`、`MASTER_SESSION_IDLE_TIMEOUT`、`MASTER_SESSION_MAX_LIFETIME` | 否 | 见配置 | 网页会话的有效期。页面在后台用 `HttpOnly` Cookie 里的刷新令牌续期访问令牌。退出登录或停用账号会立即结束其会话 |
| `MASTER_OIDC_ISSUER` | 否 | - | 启用通过 OpenID Connect 服务登录，见[用外部账号登录](#用外部账号登录)。设置后 `MASTER_OIDC_CLIENT_ID`、`MASTER_OIDC_CLIENT_SECRET`、`MASTER_OIDC_COOKIE_SECRET`（至少 32 字节）与 `MASTER_PUBLIC_URL` 为必填 |
| `MASTER_OIDC_PROVIDER_ID` | 否 | `sso` | 上游名：在重定向 URI 里，也跟在外部账号的名字后面；小写字母、数字、`-` 与 `_` |
| `MASTER_OIDC_DISPLAY_NAME` | 否 | `SSO` | 登录按钮上的名字 |
| `MASTER_OIDC_IDENTITY_KEY` | 否 | 与 issuer 相同 | 外部账号记在哪个签发方名下。只有那边换了 issuer 时才用填 |
| `MASTER_OIDC_PROVIDERS` | 否 | - | 同时开几家时，它们的上游名，逗号分隔。每一家有自己的 `MASTER_OIDC_<名>_ISSUER`、`_CLIENT_ID`、`_CLIENT_SECRET`（三项必填）、`_DISPLAY_NAME`、`_IDENTITY_KEY`、`_TRUSTED_DOMAINS` 与 `_REAUTH_DAYS`。不能和上面只有一家时的变量一起用 |
| `MASTER_SMTP_HOST`、`MASTER_SMTP_PORT`、`MASTER_SMTP_USERNAME`、`MASTER_SMTP_PASSWORD`、`MASTER_SMTP_FROM` | 否 | - | 寄验证码与通知用的发件服务器，代替 **设置 → 通知** 里的那一个，见[成员与密码](#成员与密码)。五项都写，或都不写：缺一项、有一项是空的或写得不对，主控起不来，并写明是哪一项。只在加密之后才寄：端口 `587` 用 STARTTLS，别的端口一连上就要是 TLS |
| `MASTER_AGENT_AUTH_MODE` | 否 | `enforce` | Station 令牌的校验：`off` / `warn` / `enforce`，其他值启动失败 |
| `MASTER_BOOTSTRAP_CLUSTER_ID`、`MASTER_BOOTSTRAP_AGENT_TOKEN` | 否 | - | 首次启动时登记一个集群，它的 Station 不用先登录签发令牌就能连上；安装包用它。两个一起给，或都不给。令牌是 `atlk_` 后面至少 43 个字母、数字、`-` 或 `_`。登记过集群之后不再起作用 |
| `MASTER_AGENTSDK_MAX_SNAPSHOT_MB` | 否 | 见配置 | 单份快照的大小上限 |
| `MASTER_MCP_ENABLED` | 否 | `false` | 打开 MCP 入口（Streamable HTTP，只读工具），地址是 `<MASTER_PUBLIC_URL>/mcp`，与网页同一个端口，见[连接 Claude](#连接-claudemcp)。打开时 `MASTER_PUBLIC_URL` 必填，要是 `https` 地址（只有 localhost 可以用 `http`） |
| `MASTER_MCP_TRUSTED_PROGRAMS` | 否 | - | 除 Claude 之外，还允许大家连接哪些程序：程序的客户端说明文件（client metadata document）的网址的前缀，`https`，用逗号分隔，如 `https://client.example.com/oauth/` |
| `MASTER_MCP_RATE_LIMIT_PER_MINUTE`、`MASTER_MCP_MAX_RESULT_CHARS` | 否 | 见配置 | MCP 入口的限制 |
| `MASTER_AI_SEED_PROVIDER`、`MASTER_AI_SEED_NAME`、`MASTER_AI_SEED_MODEL`、`MASTER_AI_SEED_API_KEY`、`MASTER_AI_SEED_BASE_URL` | 否 | - | 首次启动且还没有提供方时创建一个（`gemini` / `openai` / `anthropic` / `ollama` / `bedrock` / `openai-compatible`，其中 `ollama` 与 `openai-compatible` 要同时填 `MASTER_AI_SEED_BASE_URL`）。用途仍要在 **设置 → AI** 里分配 |
| `MASTER_AI_MAX_AUTO_INVESTIGATIONS` | 否 | `3` | 自动深度调查同时最多几起，多出来的排队；人点的不排队、不占名额 |
| `MASTER_AI_BEDROCK_REGION` | 否 | 见配置 | Bedrock 提供方使用的 AWS 区域 |
| `MASTER_AI_GITHUB_PRIVATE_REPOS` | 否 | - | AI 的 GitHub 工具可以读取的私有仓库（`owner/repo`，逗号分隔）；为空时只读公开仓库。不要放存有凭据的仓库 |
| `GITHUB_APP_ID`、`GITHUB_APP_SLUG`、`GITHUB_PRIVATE_KEY_PATH` | 否 | - | 用于 GitHub 连接的 GitHub App。回调地址 `<网页地址>/auth/github/callback` 在 GitHub 上那个 App 自己的设置里填，这里不用填 |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | 否 | - | AtlHyper 自身链路、运行时指标与日志的 OTLP 地址。不设时，AtlHyper 自己不会出现在 AI 应用和服务的运行时页签里 |
| `MASTER_PPROF_PORT` | 否 | `0` | 只提供 `/debug/pprof/` 的端口，让 Station 可以对 Master 做剖析；`0` 表示不开 |
| `MASTER_LOG_LEVEL`、`MASTER_LOG_FORMAT` | 否 | `info`、`text` | 日志级别与格式（`text` / `json`） |

#### Station

| 变量 | 必填 | 默认值 | 说明 |
|------|------|--------|------|
| `AGENT_MASTER_URL` | 否 | `http://localhost:8081` | Master 的地址，端口是给 Station 用的那一个（`MASTER_AGENTSDK_PORT`） |
| `AGENT_MASTER_TOKEN` | 是 | - | 在 **设置 → 集群** 签发的集群令牌，每个请求都以 `Authorization: Bearer` 发送。请当作凭据保管 |
| `AGENT_CLUSTER_ID` | 否 | kube-system 的 UID | 集群 ID，必须与登记的一致 |
| `AGENT_KUBECONFIG` | 否 | - | kubeconfig 路径；为空时取 `KUBECONFIG`，再为空则用集群内配置 |
| `AGENT_CLICKHOUSE_ENDPOINT` | 否 | - | ClickHouse 地址（如 `clickhouse://localhost:9000`）；为空时是纯 Kubernetes 模式 |
| `AGENT_CLICKHOUSE_DATABASE` | 否 | `atlhyper` | ClickHouse 数据库 |
| `AGENT_CLICKHOUSE_QUERY_MEMORY_MIB` | 否 | `4096` | 一条查询在 ClickHouse 里最多用多少内存，最多 4096。安装包按 ClickHouse 内存上限的一半设 |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | 否 | - | Station 发送外部探测结果的地址。不设时探测照常运行，但 SLO 没有外部视角的数据 |
| `AGENT_PROBE_INTERVAL`、`AGENT_PROBE_TIMEOUT`、`AGENT_PROBE_CONFIG_INTERVAL` | 否 | 见配置 | 外部探测的时间设置；每个域名自己的间隔在网页上设定 |
| `AGENT_HEALTH_ADDR` | 否 | `:8082` | 健康检查地址 |
| `AGENT_LOG_LEVEL`、`AGENT_LOG_FORMAT` | 否 | `info`、`text` | 日志级别与格式 |

### 成员与密码

**谁能进来只看一份名单。** **设置 → 成员** 里一行一个人：邮箱与等级。不在里面的，用哪种方式都进不来。加人就是填邮箱，一次可以填几个，选 1–3 级。AtlHyper 不会通知他们，要你自己说一声。第一次来时，用这个邮箱的[外部账号](#用外部账号登录)登录，或者设一个密码；之后这个邮箱就只用那一种方式登录。

**密码由本人自己设。** 第一次来与忘了密码是同一件事：在登录页点 **第一次来，或忘了密码**，邮箱会收到 6 位验证码，10 分钟内有效、只能用一次；填上它，设一个密码，就登录进来了。这个邮箱在不在名单里，页面上看到的都一样。密码至少 12 个字符，太常见的不收。设了新密码，这个人以前的登录全部退出，连着的外部程序也断开。在 **我的账号** 里改密码也凭寄到自己邮箱的验证码，改完正在用的这个浏览器也要重新登录。管理员看不到、设不了、改不了别人的密码。

**寄验证码要有发件服务器。** 用的是 **设置 → 通知** 里的那一个，和通知邮件共用；最近寄的几封寄成没有，也在那一页看。它只有管理员能改，改之前会再确认一次是你本人：换了它的人，收得到寄给别人的验证码。每种信一个小时最多寄 60 封。还没注册的人收不到验证码、或验证码总说不对时，管理员可以在 **设置 → 成员** 里他那一行的「⋯」给一条链接，用来设第一个密码。没配发件服务器时只有这一条路，登录页也不提供验证码。链接只显示一次、只能用一次，24 小时内有效；拿到它的人就能登录成那个人，所以给出之前会再确认一次是你本人。没配发信时，在 **我的账号** 里改密码凭旧密码；忘了的，由管理员点 **让他重新注册**，再给他一条这样的链接，管理员自己忘了只能用下面的命令。没有邮箱的账号（比如最初的管理员）一直是这样；可以自己在 **我的账号** 里补一个邮箱，普通成员也可以由管理员填上。

**发件服务器也可以由部署配置给**，账号就和别的密钥放在一起。用安装包时，用户名与密码放进自己的 Secret，其余写进 values：

```bash
kubectl -n atlhyper create secret generic atlhyper-smtp \
  --from-literal=username='<用户名>' --from-literal=password='<密码>'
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

这时用的是它，不是 **设置 → 通知** 里的那一个。那一页照样看得到服务器、端口、发件地址与最近寄的几封，看不到用户名，谁都不能在那里改。以前在那里填过的留着，去掉这几个变量就又用回它。`MASTER_SMTP_FROM` 要是这个账号能用来发信的地址。主控只在启动时读这些，改了 Secret 之后要重启它。

**有人换了邮箱。** 邮箱是名单的一部分，由管理员在名单里改，本人改不了。改完之后他在各处的登录全部退出，旧密码或原来的外部账号不能再用，要用新邮箱重新注册一次；账号、等级和记录都还在。旧邮箱会收到一封通知。管理员的邮箱不能由别人改，要先把他降级。

**至少留一个管理员。** 最后一个进得来的管理员不能删除、停用或降级；还没注册的不算；用外部账号而现在进不来的（在那边换了邮箱，或那一家已经从配置里去掉）也不算，**设置 → 成员** 上看得出是谁。只剩用外部账号登录的管理员时，**设置 → 成员** 会提醒：另外留一个设过密码的，免得那边用不了时没有人进得来。

**退出别处的登录。** **我的账号** 里有一个按钮：除了这个浏览器，别处的登录全部退出，连着的外部程序也断开。用外部账号登录的人也有。

**收不到验证码，或没有管理员进得来。** 能在这个命名空间里 `kubectl exec` 的人用下面的命令拿一条设密码的链接，主控开着时就能跑，账号名、邮箱都认，两样都没有的写 **设置 → 成员** 里的编号，如 `'#12'`：

```bash
kubectl -n atlhyper exec deployment/atlhyper-controller -- ./atlhyper-controller reset-password admin
```

旧密码马上作废，这个账号的登录全部退出。唯一的管理员用外部账号登录、而那边登不上了时，加上 `--switch-to-password`：这个账号改成用密码登录，以后不能再用那个外部账号。改 `MASTER_ADMIN_PASSWORD` 没有用：它只在建这个账号的时候用。

**输错太多次被锁住。** 连续输错几次密码，这个账号会锁住一段时间，最长大约一小时。已经登录着的人不受影响，以前登录过这个账号的浏览器也照样能登录。管理员可以在 **设置 → 成员** 里解锁。同一个地址错得太多时，那个地址也会锁住，但要主控认得真实的地址：前面有代理或 CDN 时设好 `MASTER_GATEWAY_CLIENT_IP_HEADER`。

### 用外部账号登录

名单里的人不设密码也行，可以用 Google 或任何标准的 OpenID Connect 服务登录。下面以 Google 为例。

**1. 在那边登记 AtlHyper。** 在 Google Cloud 控制台打开 **Google Auth Platform → 客户端**，建一个 **Web 应用** 类型的客户端，「已获授权的重定向 URI」填一条：

```text
https://atlhyper.example.com/api/v2/auth/federation/google/callback
```

它就是 `<MASTER_PUBLIC_URL>/api/v2/auth/federation/<MASTER_OIDC_PROVIDER_ID>/callback`，要逐字一致；主控启动时会把它写进日志。记下客户端 ID 与客户端密钥。

**2. 配置主控。** 用安装包的，两个密钥放进自己的一个 Secret，其余写进 values：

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

issuer 要与那边的发现文档里写的逐字相同，末尾有斜杠就带上。别的服务做法一样，换成它自己的 issuer；上游名起短一点，它在重定向 URI 里。

**谁能登录。** 只有[成员名单](#成员与密码)里的人：那边给的邮箱要在名单里，而且那边说验证过。第一次登录就直接进来，等级是名单上的。不在名单里的会说清楚，把他的邮箱加进去，让他再登录一次。这个邮箱以前用密码、或用另一家注册过的，页面会写明该用哪一种。

**每次登录都核对邮箱。** 他在那边换了邮箱的，登录全部退出，连着的外部程序断开。把新邮箱也加进名单，他再登录一次就回到原来的账号，等级按新加的那一行。

**名字。** 外部账号的名字是本人在那边随便填的，所以审计与各个页面总在后面带上上游名，如 `Alice (google)`。

**怀疑外部账号被人用了时**，在 **设置 → 成员** 里点他那一行的 **退出他的登录**：他在各处的登录全部退出，连着的外部程序也断开。他还能再登录进来，所以先让他在那边改密码，或者停用这个账号。

**连不上那边时**，只影响这一种登录：按钮会写明，恢复后自己又能用。

**那边换了 issuer 的地址**、而人都没变时，把 `MASTER_OIDC_IDENTITY_KEY` 设成原来的 issuer，以前的账号才认得出来。平时不用填，填了就不要再改。

**同时开几家。** 把上游名列进 `MASTER_OIDC_PROVIDERS`，每一家用自己的一组变量 `MASTER_OIDC_<名>_…`；`<名>` 是大写的上游名，`-` 写成 `_`。`MASTER_OIDC_COOKIE_SECRET` 仍是几家共用一个；客户端密钥（`MASTER_OIDC_GOOGLE_CLIENT_SECRET` 等）同样从自己的 Secret 里取：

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

每一家有自己的按钮和自己的重定向 URI（把上面地址里的 `google` 换成它的名字），一家连不上不影响别家。一个邮箱只能用一家：用其中一家注册过的，换成邮箱相同的另一家就进不来。只有一家时的写法随时可以换成这一种：上游名与 issuer 不变，原来的人还是原来的账号。两种写法不能混着用。写错了（比如有一家没列进去）主控起不来，报错里写着是哪个变量。给一家改名、或把它从列表里去掉之后，用它登录着的人都要重新登录一次。

**信任某些域名的邮箱。** 有的公司身份系统不说邮箱验证过没有。`MASTER_OIDC_<名>_TRUSTED_DOMAINS` 写上域名（不含子域名），从这一家来的、这些域名的邮箱就当成验证过的。只写由那边的管理者发放邮箱的域名。那边明说没验证过的也算数，因为 AtlHyper 分不出「没说」与「说没有」。不填，就只认那边说验证过的。

**隔几天回那边确认一次。** 公司在那边停掉一个人，AtlHyper 不会知道。把 `MASTER_OIDC_<名>_REAUTH_DAYS` 设成 `7`，用这一家登录的人每 7 天要重新登录一次，登完回到原来的页面；在那边被停掉的人就进不来了。他连着的外部程序也会停，最多晚一小时；已经断开的程序要重新连接一次。默认 `0`，不要求。改小之后，已有的登录也按新的天数算。

**Microsoft 365（Entra ID）。** 按标准的 OpenID Connect 服务接，但还没有用真的租户验证过。要知道四件事：

- issuer 里写自己租户的 ID，如上；写 `common`、`organizations` 不行。
- Microsoft 不说邮箱验证过没有，所以要把公司的域名写进 `MASTER_OIDC_MICROSOFT_TRUSTED_DOMAINS`。邮箱在别处的来宾因此不算数。
- 应用登记不能换。同一个人在每份登记里的编号都不一样，换了登记，所有人都变成新来的。客户端密钥到期时，在原来那份登记里换新的。
- 建议把 `MASTER_OIDC_MICROSOFT_REAUTH_DAYS` 设成 `7`：离职的人最多一周后就进不来。

### 连接 Claude（MCP）

MCP 入口让 Claude 直接查 AtlHyper，只能看、不能改。默认不开。打开时要写明大家访问的地址，再加一个变量：

```yaml
master:
  publicURL: https://atlhyper.example.com
  extraEnv:
    - { name: MASTER_MCP_ENABLED, value: "true" }
```

地址是 `https://atlhyper.example.com/mcp`，与网页同一个端口、同一个域名。主控前面的入口要把整个域名都转过来，包括 `/mcp`、`/oauth/` 与 `/.well-known/`；安装包的 Ingress 与 HTTPRoute 已经是这样。网页版、桌面版、手机版 Claude 从 Anthropic 的服务器连过来，所以这个地址要能从公网用 HTTPS 访问；Claude Code 从你自己的电脑连。

**怎么连。** **我的账号**（在写着你名字的菜单里）有地址与步骤：

- 网页版、桌面版、手机版 Claude：**Settings → Connectors → Add custom connector**，填上地址，再点 **Connect**。
- Claude Code：`claude mcp add --transport http atlhyper https://atlhyper.example.com/mcp`，然后在 Claude Code 里输入 `/mcp`。

接着登录 AtlHyper（本地账号、外部账号都行），会有一页写明是哪个程序、用的是哪个账号、它能看到什么。每次连接都会问。只有刚刚是你自己发起的连接才点允许：别人发来的这种地址，允许了就是把他的程序连到你的账号上。

**它能看到什么**，由这个人当时的等级决定，每次调用都重新核对。程序改不了任何东西，也看不到 Secret 与 ConfigMap 的内容。

**断开**在**我的账号**里，断开后它下一次调用就被拒。设了新密码、被管理员改了邮箱、退出别处的登录或被管理员退出登录、停用或删除账号时，这个人的程序全部断开；只在一个浏览器里退出登录不会断开。一次连接最长 90 天，30 天没用也会失效。

**别的程序**要用客户端说明文件（一个 `https` 网址）表明自己是谁，并且这个网址在 `MASTER_MCP_TRUSTED_PROGRAMS` 的某个前缀之下，才连得上。

**没有人登录的**，如聊天机器人，用服务账号：在**设置 → 成员**里新建，请求里带上 `Authorization: Bearer <令牌>`。

### 加密密钥丢了

`MASTER_ENCRYPTION_KEY` 与库对不上时，主控拒绝启动，报错里写明原因。先确认密钥确实找不回了：轮换密钥时把原来的密钥放进 `MASTER_ENCRYPTION_PREVIOUS_KEYS`；还原备份时用备份那时的密钥。

确实找不回时，同一条报错里给出这一次的指纹。设 `MASTER_ENCRYPTION_DISCARD_UNDECRYPTABLE=<指纹>` 再启动，主控会：

- 清空配置的密钥都解不开的凭据：模型 API Key、发件设置、通知接收人的配置（接收人的名字、类型与开关保留）。之后在设置里重新填写；
- 用当前密钥重写校验值，并在启动日志里写明每个存储清空了几条（不写内容）。

配置的密钥还解得开的凭据保留；别的数据（用户和他们的密码、事件、审计、其余设置）不动，只是之前给出去的设密码地址不能用了。指纹只对那一次有效：主控起来之后把这个变量去掉。留着也不起作用（主控会在日志里提醒），以后再有一次不匹配时指纹不同，不会被误清。不设这个变量或值不对时，对不上照旧拒绝启动，什么都不改。

---

## 项目结构

```
atlhyper/
├── atlhyper_master/        # Master
│   ├── api/                #   HTTP API、登录、权限表；查询与操作入口；网页
│   ├── intake/             #   Station 入口（快照、指令、心跳）、快照处理、最新快照的内存存储、指令队列
│   ├── detect/             #   AIOps 引擎（依赖图、基线、风险、状态机、事件）、错误分组、探测、数据断档
│   ├── investigate/        #   模型适配、工具、调查、对话、MCP 入口
│   ├── resolve/            #   改动方案（批准、执行、观察、改回）、事件处理、复盘
│   ├── notify/             #   通知管道与渠道
│   ├── auth/               #   会话、外部登录、令牌
│   ├── changes/            #   发生过的变更、版本前后对比
│   ├── code/               #   代码仓（GitHub）、从报错找到代码
│   ├── services/           #   认出服务、入口路径、调用图、运行时、剖析、AI 调用
│   ├── middleware/         #   数据库与缓存：健康、毛病、谁在用、怎么连
│   ├── machines/           #   集群外面的机器
│   ├── capacity/           #   容量
│   ├── onboard/            #   接入检查与体检
│   ├── store/              #   SQLite 存储与迁移、备份
│   ├── self/               #   配置、主控自己的遥测与剖析
│   ├── commands/           #   命令行（账号、备份）
│   └── shared/             #   各组都能用的类型、代码与函数
│
├── atlhyper_station/       # Station：读 Kubernetes、查询、执行指令，里面带着 Collector
│   ├── sdk/                #   Kubernetes 与 ClickHouse 客户端
│   ├── repository/         #   Kubernetes 资源与 ClickHouse 查询
│   ├── service/            #   快照、指令、外部探测
│   ├── concentrator/       #   时序聚合
│   ├── scheduler/          #   快照、指令、心跳的循环
│   ├── gateway/            #   与 Master 通信
│   └── collector/          #   编在里面的 OpenTelemetry Collector
│
├── atlhyper_web/           # 网页界面（Next.js）
│   └── src/
│       ├── app/            #   页面
│       ├── ui/             #   按页面区域划分的组件
│       ├── queries/        #   取数
│       ├── api/            #   API 客户端
│       └── i18n/           #   中文、日文与英文
│
├── api/                    # OpenAPI 规格（openapi.yaml），前端类型由它生成
├── model/                  # Master 与 Station 共用的数据模型
├── common/                 # 共用包（logger、crypto、gzip 等）
├── cmd/                    # 入口
├── deploy/docker/          # Dockerfile
├── deploy/helm/            # Helm 安装包与它的测试
├── tools/                  # 开发工具
└── docs/                   # 截图与译文
```

---

## AIOps 引擎

引擎在每份快照到达时运行。它的设计原则是每个分数都能解释：每个风险值都能追溯到产生它的输入和规则，不用黑盒模型。

### 依赖图

由每份快照构建：

```
Ingress / entry ──routes_to──▶ Service ──selects──▶ Pod ──runs_on──▶ Node
                                 │
                                 └──calls──▶ Service (from traces)
```

只出现在链路或日志里的服务也在图上。Job 和 CronJob 也在图里，作为记录失败的落点。

### 基线与信号

- **统计型** — 每个对象的指标（节点的用量与压力、Pod 的重启与就绪、链路中服务的请求量、错误率和延迟、入口的错误率和延迟、日志条数）与按对象学到的指数移动平均及其波动范围比较。
- **比平时差、一直没好** — 服务的错误率、P95 延迟、错误日志和请求量，与前 7 天的同一时刻、变差之前的几小时比。每个接口还与它自己平时的 P95 比：只占百分之几的接口变慢了，整个服务看着正常也找得出来。
- **确定性** — 明确的故障不需要基线：OOMKilled、CrashLoopBackOff、拉取镜像与配置错误、容器反复崩溃、Deployment 不可用、Job 失败、重要的 Kubernetes 事件、错误日志突增。

### 风险评分

分三步：根据一个对象自身的信号算局部风险；加上时间权重，让新出现的问题更受重视；再沿依赖图传播，让一个对象的风险反映它所依赖的对象。

### 状态机与事件

```
Healthy ──▶ Warning ──▶ Incident ──▶ Recovery ──▶ Stable
               ▲                         │
               └──── problem returns ────┘
```

状态变化要求风险在门槛之上或之下持续一段时间，短暂的尖峰不会开立事件。事件连同成员、时间线、处理人、证据、调查结果、方案和复盘存进 SQLite。

---

## 安全

### 权限等级

服务端是唯一的权限来源。每个接口都声明所需的权限，调用方无权查看的字段在服务端就去掉。

| 等级 | 对象 | 能看、能做什么 |
|------|------|----------------|
| 0 | 未登录的访客，以及被管理员降到这一级的成员 | 集群的状态与形状：资源、事件、指标、硬件、SLO、服务的聚合数据、AIOps、日志条数 |
| 1 Viewer | 由管理员提升 | 再加内容：应用日志的正文、链路、环境变量的值、指令历史、剖析、代码改动、节点和机器上跑着哪些程序、提问页 |
| 2 Operator | 由管理员提升 | 再加改动与可能带凭据的内容：有哪些 Secret 与它们的键名、ConfigMap 的内容、容器日志、集群操作、批准方案、发起调查、处理事件与复盘、通知（发件服务器只能看）、SLO 目标、审计日志、查看 AI 设置、服务记录下来的大模型提示词 |
| 3 Admin | 由管理员提升 | 再加 Secret 的内容与系统设置：成员与等级、发件服务器、AI 设置、GitHub、集群登记 |

未登录的访客属于 0 级。如果不希望这些数据被看到，请在网络层面限制对网页地址的访问。

### 其他措施

- **登录** — 本地账号（密码只存哈希：argon2id；从旧版本升上来的账号，下次登录之前是 bcrypt），或 OpenID Connect 服务。只有成员名单里的邮箱进得来，而且要证明邮箱是他的：收得到寄过去的验证码，或那边说验证过（或域名是你对那一家写明信任的）。一个邮箱只用一种方式登录。不管填的是哪个邮箱，要验证码得到的回答都一样；验证码只存哈希，试错 5 次就作废。每个请求都从数据库读取当前的等级和账号状态，不信任令牌里的内容。登录尝试有频率限制：放进来的每一次都记入审计，超过限制被挡掉的不记。给出能设别人第一个密码的链接、改别人的邮箱、让人当上管理员（加进名单时也算）、重新启用一个停用的管理员、签发服务账号令牌之前，要管理员再确认一次是本人。
- **Secret** — Secret 的值只在 Admin 请求时经 Station 读取，每次读取都写进审计日志。AtlHyper 自己的凭据哪一级都看不到，它自己的工作负载也不能在页面上换镜像、改副本数。
- **审计** — 登录、操作、方案的批准、设置的改动以及敏感内容的读取都会记入审计。没有登录的人不停地试着改东西时，每分钟只逐条记前几次被拒的，其余合成一条、写明多少次。
- **库中的凭据** — 模型 API Key 和通知用的凭据用 `MASTER_ENCRYPTION_KEY` 加密存储。集群令牌和服务账号令牌只存哈希，签发时只显示一次。
- **AtlHyper 自己的遥测** — 设了 `OTEL_EXPORTER_OTLP_ENDPOINT` 时，AtlHyper 自己收请求的段不记客户端地址与 UA，导出的日志只带用户编号：不带用户名、角色、客户端地址和 Station 的原始错误。主控的标准输出里仍有这些，只有能读它容器日志的人看得到；谁在什么时候从哪里做了什么，看审计。
- **Station** — Station 的每个请求都带着所属集群的令牌；默认拒绝没有有效令牌的请求。
- **外部程序** — 经 MCP 连上来的程序只能读，看到的就是允许它的那个人当时看得到的。令牌由主控自己签发，只存哈希，每次调用都查库：断开、停用账号、调低等级，下一次调用就生效。允许、拒绝、断开都记入审计，每次工具调用也记，写明经由哪个程序。
- **AI 的输出** — 发给外部模型和 MCP 客户端的文本，在发出前把形似凭据的字符串替换掉。从其他服务记录下来的提示词和回答只有 Operator 及以上可以查看，每次查看都记入审计。
- **代码** — 代码里不硬编码任何凭据，所有凭据都来自环境变量或加密存储的设置。

---

## 许可证

MIT

---

## 链接

- [GitHub 仓库](https://github.com/bukahou/atlhyper)
