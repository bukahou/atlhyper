# AtlHyper

**AI 時代の次世代 Kubernetes SRE プラットフォーム**

[English](../../../README.md) | [中文](README_zh.md) | 日本語

---

AtlHyper は Kubernetes 向けの SRE プラットフォームです。1 つまたは複数のクラスターを見守り、メトリクス・トレース・ログ・SLO・変更・Kubernetes の状態を、障害チェーン付きのインシデントにまとめます。AI モデルに調査させ、人が承認する変更を提案させることもできます。

解決したいのはよくある問題です。これらのシグナルは普通ばらばらのツールにあり、障害のときにそれをつなぎ合わせるのは当番の人の仕事になっています。AtlHyper はすべてのシグナルを同じ対象（入口・サービス・Pod・ノード）に結び付け、対象同士の依存グラフを持ち、どの問題が最初に起き、何に影響したかを割り出します。

3 つの部分からできています。

- **Master** — 状態を持ち、どこに問題があるかを判断し、API と Web 画面を提供します。1 つだけです。
- **Station** — クラスターごとに 1 つ。そのクラスターのトレース・ログ・メトリクスを受け取って保存し、Kubernetes を読み、コマンドを実行します。Station から Master に接続するので、クラスターでインバウンドのポートを開く必要はありません。
- **Agent** — ノードごとに 1 つ。そのノードにしか分からないデータを Station に送ります。CPU、メモリ、ディスク、ネットワーク、各 Pod の使用量と、有効にした場合はコンテナのログです。同じノードのアプリケーションが送るトレース・ログ・メトリクスも受け取り、Station に渡します。

Station を設定する変数の名前は、いまも `AGENT_*` です。

---

## 機能

### インシデント

- **概要のブリーフ** — ホーム画面の上部に、ルールで生成した要約（状態、見出し、数文の本文、おすすめの質問）と、リクエスト数・エラー率・P95 レイテンシ・リスクスコアを表示します。
- **インシデントと障害チェーン** — インシデントは AIOps エンジン、組み込みの検知、自分で決めたアラート条件のいずれかで開かれます。各インシデントには障害チェーンがあり、影響を受けたメンバーを共通の時間軸に並べ、それぞれがいつ始まり発生源から何分遅れたかを示し、各段に根拠を添えます。
- **まとめ** — 同じ障害から生じたインシデントは関連付けられます。下流のインシデントは依存グラフに沿って発生源のインシデントの配下に入り、同時に始まったもの（同じ検知、ノードの停止、同じワークロードのレプリカ）は 1 つのグループになり、調査も通知も 1 回で済みます。回復してすぐに問題が戻った場合は同じインシデントとして扱います。
- **担当と引き継ぎ** — インシデントを担当する、メモを付けて別の人に引き継ぐ、担当を外れる。どの操作もインシデントのタイムラインに残ります。
- **振り返り** — 回復後に振り返りを書きます。検知・通知・対応開始・回復の 4 つの時刻、影響、根本原因、今後の対応を含みます。下書きは AI モデルが書き、人が直して確定するか、「不要」にします。

### AI による調査と変更

- **調査** — AI モデルが読み取り専用のツール（クラスターの状態、メトリクス、トレース、ログ、変更、GitHub 接続時はコード）でインシデントを調べ、根本原因、確かめたこと、除外したこと、まだ不確かなこと、調査の手順を示します。
- **質問** — クラスターについて対話形式で質問できます。同じツールを使い、回答はストリーミングで返ります。
- **変更プラン** — 調査が具体的な変更（再起動、スケール、ひとつ前のイメージへの戻し、イメージの更新、リソースの設定、プロファイルの取得）を挙げた場合、AtlHyper はそれをプランにできます。人が承認すると AtlHyper がコマンドを送り、しばらく結果を見守り、効果がなく元に戻せる変更なら元に戻します。レプリカ数を HPA が管理しているオブジェクトや、自動同期の Argo CD アプリケーションが管理しているオブジェクトは直接変更しません。
- **自動化の段階** — AtlHyper にどこまで任せるかは管理者が決めます。[自動化と AI](#自動化と-ai) を参照してください。

### シグナル

- **サービスと依存グラフ** — 影響の大きい順のサービス一覧、4 層の依存グラフ（入口、ゲートウェイとフロントエンド、業務サービス、データ）、サービス詳細（エンドポイント、ランタイムメトリクス〔スレッドまたは goroutine、メモリ、GC 停止、コネクションプール〕、K8s イベント、設定、前後比較付きのリリースマーカー）。
- **トレース** — サービスと所要時間で絞り込むトレース一覧、ウォーターフォール表示、各スパンの属性、同じリクエストのログ。
- **ログ** — 検索と絞り込み、レベル別の件数の推移、トレースとつながった構造化ログ。
- **エラー** — サービス・エラーの種類・操作ごとに同じエラーを 1 件にまとめ、新規・再発・増加・継続を示し、発生箇所、失敗したリクエストの共通点、サンプル、最近のコード変更を添えます。
- **変更** — ロールアウト、スケール、設定の変更、Job、ノードの cordon と再起動、Pod イメージのその場での変更、AtlHyper が送ったコマンドとプラン、設定の変更を 1 本のタイムラインにまとめます。判別できる場合は誰が行ったか（AtlHyper、Argo CD、HPA、ロールアウト再起動、kubectl、スケジュール）を示します。
- **SLO と外形監視** — 公開ドメインごとの SLO 目標、エラーバジェット、レイテンシ分布を、入口のメトリクスから出します。Station は各公開ドメインへのプローブも行い、開けるかどうかと証明書の期限を記録します。
- **インフラと容量** — ノードのハードウェアメトリクスと健全性、21 種類の Kubernetes リソース。ボリューム・ノードのメモリ・スケジュール可能なメモリがいつ尽きるかの予測と、リクエスト量と実際の使用量が離れているワークロード（直す変更をプランにできます）。
- **AI アプリ** — クラスター内で LLM を呼び出しているサービス（AtlHyper 自身を含む）。OpenTelemetry の GenAI の規約に沿ったトレースから、呼び出し回数、トークン使用量、エラー、サービスが記録していればプロンプトと応答を表示します。
- **オンデマンドのプロファイル** — コンテナに `pprof` という名前のポートを持つ Pod から、CPU・ヒープ・goroutine のプロファイルを取得します。
- **収集状況** — 上部バーに、各シグナル（メトリクス、トレース、ログ、SLO、Kubernetes）のデータの新しさと、コレクターがオンラインかどうかを表示します。

### 運用と管理

- **マルチクラスター** — クラスターを登録し、それぞれの Station にトークンを発行します。
- **クラスター操作** — Pod とワークロードの再起動、スケール、イメージの更新、ノードの cordon / uncordon。送る前に、関係する事実と注意点をダイアログに表示します。
- **通知** — メール（SMTP）と Slack（Webhook）。ルーティングルール、サイレンス、抑制、グループ化、繰り返し通知、再送、送信履歴に対応します。組み込みの検知は 1 つずつ止められます。
- **権限とログイン** — 4 段階の権限レベル。入れる人は 1 つのメンバー一覧だけで決まり、自分で設定したパスワードか OpenID Connect プロバイダーでログインします。サービスアカウントのトークンは MCP エンドポイントで使います。
- **監査ログ** — 誰がいつ何をし、結果がどうだったか。
- **MCP サーバー** — Claude などの AI クライアントが AtlHyper の読み取り専用ツールを使えるようにする、任意のエンドポイントです。AtlHyper にログインして許可するだけでつながり、別の認可サーバーは要りません。
- **GitHub** — GitHub App を接続すると、AI がコードとコミットを読めるようになり、リリースに含まれたコミットも表示されます。
- **多言語** — Web 画面は中国語・日本語・英語に対応しています。

---

## 自動化と AI

AI の機能はすべてモデルを必要とします。管理者が **設定 → AI** でモデルのプロバイダーを追加し用途に割り当てるまで、AI の機能は動きません。対応プロバイダーは OpenAI（と互換 API）、Anthropic、Google Gemini、Ollama、AWS Bedrock です。モデルは自由に設定でき、AtlHyper は特定のモデルに依存しません。

| 用途 | 使われる場所 |
|------|--------------|
| インシデント要約（`background`） | インシデントの短い要約 |
| 調査（質問）（`chat`） | 質問ページ |
| 詳細分析（`analysis`） | インシデントの調査と振り返りの下書き |

用途ごとに、プロバイダー、1 日と 1 か月のトークン数・呼び出し回数の上限、上限を使い切ったときに切り替えるモデルを設定できます。

AtlHyper にどこまで任せるかは、次の 4 段階のいずれかで決まります。

| 段階 | 何が起きるか | 既定 |
|------|--------------|------|
| 0 見るだけ | 自動では調査しません。調査は人が手動で始めます | |
| 1 調査 | 選んだ重大度以上のインシデントを自動で調査します。プランは作りません | はい（「詳細分析」にモデルを割り当てた後） |
| 2 承認後に実行 | 調査が挙げた変更をプランにし、人の承認を待ちます | オフ。管理者がオンにします |
| 3 自分で実行 | 許可リストに合うプランは承認を待たずに実行します。それ以外は段階 2 と同じく承認を待ちます | オフ。管理者がオンにします |

段階 3 の許可リストに入れられるのは、再起動、スケール、ひとつ前のイメージへの戻し、プロファイルの取得だけで、それぞれ対象の種類と名前空間を限定します。イメージの更新とリソースの変更は常に人の承認が必要です。`kube-*` の名前空間と AtlHyper 自身の名前空間での変更、レプリカ数を 0 にする変更、調査したインシデントと（AtlHyper 自身の記録で）関係のない対象の変更は、許可リストに入れても承認が必要です。

---

## 技術スタック

| コンポーネント | 技術 | 説明 |
|----------------|------|------|
| **Master** | Go 1.26 + net/http + SQLite | Web UI と API の提供、状態、AIOps エンジン、AI、プラン、通知、MCP エンドポイント |
| **Station** | Go 1.26 + client-go、OpenTelemetry Collector、ClickHouse | クラスターのスナップショット、コマンド実行、外形監視。トレース・ログ・メトリクスの受信、保存、クエリ |
| **Agent** | 1 つのプログラム。node_exporter と OpenTelemetry Collector のライブラリを組み込んでいます | 1 つのノードとその Pod のメトリクス。有効にした場合はコンテナのログも。同じノードのアプリケーションが送るデータも渡します |
| **Web** | Next.js 16 + React 19 + TanStack Query + Zustand | Web 画面。静的ファイルに書き出して Master に組み込みます。グラフと依存グラフは SVG で描画 |
| **AI** | OpenAI（と互換）/ Anthropic / Gemini / Ollama / AWS Bedrock | 調査、対話、要約、振り返りの下書き |

---

## システムアーキテクチャ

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

## スクリーンショット

### 概要
上部のブリーフ、リクエスト数・エラー率・P95 レイテンシ・リスクスコア、注意が必要なサービス・外部向けの入口・ノード・ログ・インシデント・変更。

![概要](../img/01-overview.png)

### インシデント
対応中と回復済みのインシデント、直近 7 日間の日ごとの件数、繰り返し問題が起きている対象。

![インシデント](../img/02-incidents.png)

### インシデント詳細
影響範囲、共通の時間軸に並べた障害チェーン（発生源、その依存先、配下にまとめられたインシデント）と、各段の証拠。

![インシデント詳細](../img/03-incident-detail.png)

### 変更
ロールアウト、スケール、設定の変更、Job、ノードのイベントを 1 本のタイムラインにまとめ、誰が行ったかを示します。

![変更](../img/04-changes.png)

### サービス
影響の大きい順のサービスと、リクエスト数・エラー率・レイテンシ。

![サービス](../img/05-services.png)

### 依存グラフ
4 層（入口、ゲートウェイとフロントエンド、業務、データ）。右側に選んだサービスの詳細を表示します。

![依存グラフ](../img/06-service-map.png)

### サービス詳細
1 つのサービスの状態、エンドポイント、ランタイムメトリクス、K8s イベント、リリースマーカー。

![サービス詳細](../img/06-service-detail.png)

### エラー
サービス・種類・操作ごとにまとめたエラー。新規・再発・増加・継続を示します。

![エラー](../img/07-errors.png)

### AI アプリ
LLM を呼び出しているサービス。用途ごとの呼び出し回数、トークン使用量、エラー。

![AI アプリ](../img/08-ai-apps.png)

### インフラ
ノードの CPU・メモリ・ディスク・Pod とハードウェアの健全性。

![インフラ](../img/09-infra.png)

### 容量
ボリュームとメモリがいつ尽きるか、リクエスト量と実際の使用量が離れているワークロード。

![容量](../img/09-infra-capacity.png)

### ログ
レベル別・サービス別の件数の推移。ログ本文は「閲覧者」権限で表示され、[コンテナから集めたもの](#コンテナのログを集める)は「運用担当」権限が必要です。ゲストには件数だけが見えます。

![ログ](../img/10-logs.png)

### トレース
サービスごとのリクエスト数、エラー率、P95、最も遅いスパン。トレースの一覧と詳細は「閲覧者」権限で表示されます。

![トレース](../img/11-traces.png)

---

## データフロー

### Station ↔ Master

```
[スナップショット]  Station ──▶ Master
                    Kubernetes のリソースとイベントに、ClickHouse から取得した時間窓ごとの集計
                    （サービス、サービス間の呼び出し、入口の SLO、ノードのメトリクス、ログ）を加えたもの

[コマンド]          Master のキュー ◀── Station がポーリング ──▶ 実行 ──▶ 結果 ──▶ Master
                    書き込み：再起動、スケール、イメージの更新、リソースの設定、cordon / uncordon
                    読み取り：トレース・ログ・メトリクス・プローブ結果のクエリ、Pod のログ、
                              ConfigMap と Secret の値、プロファイルの取得

[ハートビート]      Station ──▶ Master（接続状態）
```

ClickHouse にしかないデータ（個々のトレース、ログ本文、長い時間範囲）は必要なときにコマンド経路で取り寄せるので、Master 自身が ClickHouse に接続することはありません。

### テレメトリパイプライン

```
[トレース・ログ・メトリクス]  アプリケーション ──▶ Agent ───▶ Collector ──▶ ClickHouse
[ノードメトリクス]            ノード上の Agent ─────────────▶ Collector ──▶ ClickHouse
[クラスター外のマシン]        Agent ──────▶ Master ─────────▶ Collector ──▶ ClickHouse
[コンテナのログ]              ログファイル ──▶ Agent ───────▶ Collector ──▶ ClickHouse
[Pod メトリクス]              kubelet ────────▶ Agent ──────▶ Collector ──▶ ClickHouse
[入口メトリクス]              Ingress またはゲートウェイ ───▶ Collector ──▶ ClickHouse
[プローブ結果]                Station のプローブ（OTLP） ───▶ Collector ──▶ ClickHouse
                                                              └──── Station の中 ────┘
```

Station は Collector の ClickHouse exporter が書く標準のテーブルを読みます。入口のメトリクスは特定の実装に依存しない名前（`ingress_request_total`、`ingress_request_duration_bucket`）でクエリし、Ingress やゲートウェイのメトリクスは Collector がこの名前に揃えます。Helm チャートは、コミュニティ版の ingress-nginx、Traefik、Cilium の Gateway API についてこれを行います。サービス間の呼び出しはトレースから得るため、サービスメッシュは不要です。コンテナのログは、指定した Namespace のものだけを集めます。

---

## デプロイ

### Kubernetes へのインストール（Helm）

コマンド 1 つで、Master、Station、そして各ノードに 1 つずつの Agent を 1 つの Namespace にインストールし、クラスターを登録して接続します。

必要なもの：

- Linux ノード（amd64 または arm64）の Kubernetes 1.29 以降と、Helm 3.14 以降。[対応環境](#対応環境)も参照してください。
- デフォルトの StorageClass（または `persistence.storageClass`）と、合計 21 GiB のボリューム。
- ClusterRole を作成できる権限。
- metrics-server を推奨します。ノードと Pod の CPU・メモリ使用量はここから取得します。
- クラスターで Pod Security Standards を有効にしている場合は、レベルが `privileged` の Namespace。Agent がノードのネットワークとファイルシステムを使うためです。

OpenTelemetry Operator と cert-manager は不要です。

```bash
git clone https://github.com/bukahou/atlhyper.git && cd atlhyper

helm install atlhyper ./deploy/helm/atlhyper \
  --namespace atlhyper --create-namespace \
  --set clusterId=my-cluster
```

**v4 はまだ正式リリースされていません**。上のコマンドが求めるイメージはまだ存在しないため、それまでは `dev` ブランチを使い、イメージを自分で指定してください。[controller](https://github.com/bukahou/atlhyper/pkgs/container/atlhyper-controller) と [station](https://github.com/bukahou/atlhyper/pkgs/container/atlhyper-station) のそれぞれで最新の `dev-…` タグを使います。変更のあったほうだけがビルドされるため、2 つのタグはたいてい異なります。

```bash
git clone --branch dev https://github.com/bukahou/atlhyper.git && cd atlhyper

helm install atlhyper ./deploy/helm/atlhyper \
  --namespace atlhyper --create-namespace \
  --set clusterId=my-cluster \
  --set master.imageTag=<controller-tag> --set station.imageTag=<station-tag>
```

`clusterId` は AtlHyper でのこのクラスターの名前です。イメージは GitHub Container Registry（ghcr.io）から取得し、チャートに書かれた正式バージョン（`Chart.yaml` の `appVersion`）を使います。別のビルドを使う場合は、`image.tag` に [controller](https://github.com/bukahou/atlhyper/pkgs/container/atlhyper-controller)、[station](https://github.com/bukahou/atlhyper/pkgs/container/atlhyper-station) イメージの公開済みタグを指定します。2 つのタグが異なる場合は `master.imageTag`、`station.imageTag` を個別に指定します。

Web UI を開き、`admin` と生成されたパスワードでサインインします。

```bash
kubectl -n atlhyper get secret atlhyper-secrets -o jsonpath='{.data.MASTER_ADMIN_PASSWORD}' | base64 -d; echo
kubectl -n atlhyper port-forward svc/atlhyper-controller 8080:8080    # http://localhost:8080 を開く
```

続いて**環境チェック**を開きます（足りないデータがあるときは概要の一番上にリンクが出ます。⌘K からはいつでも開けます）。クラスターについて分かったこと、届いているデータ、届いていないものを有効にする方法が書かれています。

デフォルトでは Web UI と API にはクラスター内からしかアクセスできません。Ingress、NodePort、LoadBalancer は作成しません。Web UI を公開するには `ingress.*` または `gateway.*`（Gateway API）を使い、HTTPS で提供してください。ブラウザーがサインインを保持するのは HTTPS か localhost のときだけです。

#### アプリからデータを送る

アプリケーションはトレース・ログ・メトリクス（OTLP）を `http://atlhyper-otel-collector.atlhyper.svc:4317`（gRPC）または `:4318`（HTTP）に送ります。ヘルスチェックのトレースは保存しません：`/actuator/health`、`/healthz`、`/livez`、`/readyz`、`/health`、`/-/healthy`、`/-/ready`。

- **アプリケーションと同じノードの Agent がデータを受け取り**、Station に渡します。Station が再起動する間は、受け取ったデータをメモリにためておきます。いっぱいになると受け取りを断り、SDK があとで送り直します。どの Pod が送ったかは Station がこれまでどおり見分けるので、アプリケーション側の設定は要りません。
- **アプリケーションの接続先を制限しているネットワークポリシー**では、ノードのアドレスの TCP ポート 19317（gRPC）と 19318（HTTP）を許可してください。Cilium では `host` エンティティです。Agent はノードのネットワークを使うためです。
- **Agent を使えない場合は、アプリケーションから Station に直接送ります。** Agent のないノード（Windows、仮想ノード）でアプリケーションが動いている場合と、Agent がクラスターのネットワークを見分けられない場合です。Agent は自分のノードとその上の Pod からの接続だけを受け付けます。flannel（k3s）と Cilium は見分けられ、テストもしています。Calico と、EKS・GKE・AKS・kind のネットワークは Pod のつなぎ方が同じなので見分けられます。OVN-Kubernetes（OpenShift）、Antrea、Weave と、macvlan や ipvlan でつないだ Pod は見分けられません。その場合はアプリケーションの接続も断り、Agent のログに書きます。アドレスは同じままです。

  ```bash
  helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values \
    --set agent.applications.route=station
  ```
- **アプリケーションがトレースの一部だけを送る場合**、その割合がトレースに書かれていれば（`tracestate` の `ot=th:`。Collector の `probabilistic_sampler` が書きます）、毎秒のリクエスト数と件数を割合で戻して表示します。各言語の SDK が既定で使うサンプラーは割合を書きません。アプリケーションが `http.server.request.duration` メトリクスも送っていれば、AtlHyper が両者を比べてサービスに印を付けます。このときの件数は届いた分だけです。エラー率とレイテンシはどちらの場合も正しく出ます。
- **自前の Collector を経由して送る場合**は、その Collector に `k8sattributes` プロセッサーを追加してください。データに Pod の名前がないと、AtlHyper はサービスがどこで動いているか判断できません。

#### インストールされるもの

| Pod | 役割 | コンテナ | ボリューム |
|-----|------|----------|------------|
| `atlhyper-controller-…` | Master。Web UI と API も提供 | `controller` | `atlhyper-controller-data` 1 GiB |
| `atlhyper-station-0` | Station：テレメトリーを受け取り（`collector`）、保存し（`clickhouse`）、Kubernetes を読んでコマンドを実行します（`station`） | `clickhouse`、`collector`、`station` | `atlhyper-station-data` 20 GiB |
| `atlhyper-agent-…` | Agent。ノードごとに 1 つ | `agent` | - |

チャートは常に Master 1 つと Station 1 つを一緒にインストールします。Station だけをインストールして、別のクラスターの Master に接続することはまだできません。

#### 対応環境

| | 環境 | 知っておくこと |
|---|---|---|
| **正式対応** | 自分で運用する Kubernetes と k3s（1.29 以降）。amd64・arm64 の Linux ノード。OpenTelemetry を送るアプリケーションと、何も送らないアプリケーション。クラスター外の Linux マシン（[クラスター外のマシン](#クラスター外のマシン)を参照） | ここでの問題は不具合です。ご報告ください。入口のリクエスト数・エラー率・レイテンシは、コミュニティ版の ingress-nginx、Traefik、Cilium の Gateway API から取得します。[入口のリクエスト](#入口のリクエスト)を参照してください |
| **使えるが一部は見られない** | 通常ノードの EKS・GKE・AKS。Envoy Gateway、Istio、Linkerd。OpenShift。Prometheus メトリクスしかないアプリケーション。クラスター外の Mac（Apple シリコン） | マネージドクラスターのコントロールプレーンは見えません。ほかのゲートウェイとサービスメッシュは外部プローブだけです。OpenShift では Agent（ノードのネットワークとファイルシステムを使います）を許可し、`agent.applications.route=station` を設定する必要があります。Route は読みません。アプリケーションの Prometheus メトリクスは収集しません |
| **非対応** | Windows ノード。GKE Autopilot と EKS Fargate。IPv6 のみのクラスター。F5 の NGINX Ingress Controller のリクエスト数。HTTP 以外の入口 | Windows ノードが混ざったクラスターでは、そのノードには何も置かず、ほかは普段どおり動きます。その上のアプリケーションからは `agent.applications.route=station` で送れます。Autopilot と Fargate では Agent を動かせません。テレメトリーを受け取るポートは IPv4 で待ち受けます |

これまで AtlHyper を長く動かしたのは、Kubernetes 1.32 と Cilium の組み合わせだけです。このほか、リリースの前には毎回、GitHub のマシンで 1 ノードの k3s 1.35 を 3 つ起動し（入口はそれぞれ Traefik、コミュニティ版 ingress-nginx、Cilium の Gateway API）、`size=small` で入れてリクエストを送り、画面の数字が送った数と合うかを確かめています。4 つ目ではクラスター外のマシンを 1 台つなぎ、しばらく通信を切って、欠けも二重計上もないこと、スクリプト・コンテナ・ログが見えることを確かめます。表のほかの部分は、各製品のドキュメントと、実際のクラスターを使わないテストに基づきます。違いがあればお知らせください。

#### よく使う設定

すべての説明は `deploy/helm/atlhyper/values.yaml` にあります。あとで変更するときは、[アップグレード](#アップグレード)のコマンドに `--set station.rbac.readOnly=true` のように付け加えます。

| 設定 | デフォルト | 説明 |
|------|------------|------|
| `telemetry.enabled` | `true` | `false` にすると Master と、Collector と ClickHouse を含まない Station だけをインストールします。リソース、インシデント、変更、操作は使えますが、トレース・ログ・メトリクス・SLO はありません |
| `station.rbac.readOnly` | `false` | `true` にすると Station は読み取りだけになります。再起動、スケール、イメージ更新、リソース変更、Pod 削除、cordon は拒否されます |
| `station.rbac.readSecrets` | `true` | `false` にすると Secret を読む権限を与えません。Web UI に Secret の一覧がなくなり、中身も見られず、Secret が変わったことも記録されません |
| `secrets.existingSecret` | - | キーを生成せず、自分の Secret を使います |
| `station.retention` | `168h` | トレース・ログ・メトリクスの保持期間。最初のインストールのときに決めます。あとから変えても効きません |
| `station.clickhouse.persistence.size` | `20Gi` | トレース・ログ・メトリクスを保存するボリュームのサイズ。大きくすることだけができます（[アップグレード](#アップグレード)を参照） |
| `station.clickhouse.holdInMemory` | `60s` | 新しいデータをボリュームに書く前に ClickHouse のメモリに置いておく時間です。`10s` から `5m` まで、`0s` ならすぐに書きます。置いている間も検索でき、通常の再起動では失われません。ClickHouse が強制終了されたときやノードの電源が落ちたときは、最大でこの時間分が失われます。すぐに書くと同じデータを何度も書き直すため、小容量の SSD が早く消耗します。外部の ClickHouse では使いません |
| `station.clickhouse.enabled`、`station.clickhouse.externalEndpoint`、`station.clickhouse.externalPassword` | `true`、-、- | 既存の ClickHouse を使います（`host:9000`、TLS なし。クラスターごとに 1 つのデータベース）。パスワードは必須です |
| `agent.nodeExporter.enabled`、`agent.nodeExporter.existingAddress` | `true`、- | すでにある node_exporter を使います（[下](#すでにある-node_exporter-を使う)を参照） |
| `agent.applications.route` | `agent` | `agent`：アプリケーションは自分のノードの Agent に送ります。`station`：Station に直接送ります。[必要になる場合](#アプリからデータを送る)を参照。`prepare`：[`station` から `agent` への切り替え](#アップグレード)を途切れずに行うためのものです |
| `agent.containerLogs.namespaces` | `[]` | コンテナの出力をログとして集める Namespace（[下](#コンテナのログを集める)を参照） |
| `agent.kubelet.enabled` | `true` | Pod とコンテナの CPU・メモリの使用量、ボリュームの使用量。各 Agent が自分のノードの kubelet から読み取ります。`false` にすると収集せず、Agent は Kubernetes のアカウントを一切持ちません |
| `station.collector.scrape.ingress` | `true` | SLO に使う入口のリクエスト数・エラー率・レイテンシ。認識できるものと、有効にする必要があるものは[下記](#入口のリクエスト)を参照 |
| `station.collector.scrape.ciliumEnvoy` | `auto` | そのうち Cilium の Gateway API だけの設定。`false` で除外します |
| `station.collector.scrape.ciliumDrops` | `false` | 各ノードで破棄されたパケットの数と理由。Cilium の Hubble から取得します（`drop` メトリクスを有効にしておく必要があります）。参考情報として表示するだけで、通知はしません |
| `station.collector.scrape.middleware` | `true` | クラスター内のデータベースとキャッシュ自身の状態。コンテナイメージから見分けます：TiDB（PD・TiKV を含む）と、パスワードのない Redis・Valkey。Station とその Collector が 1 分ごとに各 Pod へ接続し、読み取りだけを行います。パスワードを試すことはありません。パスワード付きの Redis、PostgreSQL、MySQL には[読み取り専用アカウントが必要](#データベースとキャッシュの読み取り専用アカウント)で、用意するまでは何が足りないかを一覧に示します。`false` にすると一覧には出ますが、どこにも接続しません |
| `master.extraEnv` | `[]` | [設定リファレンス](#設定リファレンス)の任意の変数（[外部アカウントでのログイン](#外部アカウントでのログイン)や[メールサーバー](#メンバーとパスワード)など）。パスワードは `valueFrom` で自分の Secret から渡します |

#### すでにある node_exporter を使う

Agent はノードを自分で読み取り、メトリクスの名前は node_exporter と同じです。そのためのポートは開かないので、いまある node_exporter はそのまま動かしておけます。自分の node_exporter を使う場合は、ノード自身から見たアドレスを指定します。

```bash
helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values \
  --set agent.nodeExporter.enabled=false \
  --set agent.nodeExporter.existingAddress=127.0.0.1:9100
```

ノードのアドレスだけで待ち受けている場合は、シングルクォートを付けて `'$(NODE_IP):9100'` と書きます。各ノードでそのノードのアドレスに置き換わります。IPv6 では `'[$(NODE_IP)]:9100'` と書きます。

ノード上で、暗号化なしの HTTP で、認証なしに読める必要があります。Pod ネットワークで動いていてノードにポートを開いていないものは使えません。HTTPS だけのもの、認証が必要なものも使えません。node_exporter のないノードには、ハードウェアのメトリクスがありません。

#### コンテナのログを集める

デフォルトでは集めません。OpenTelemetry でログを送っているアプリケーションには必要ありません。データベースなど、それ以外のものについては、Namespace の名前を書くと、そこにあるコンテナが標準出力と標準エラーに書いた内容を Agent が集めます。

```bash
helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values \
  --set agent.containerLogs.namespaces='{database,shop}'
```

- アプリケーションがすでに OpenTelemetry でログを送っている Namespace は書かないでください。すべての行が 2 つずつ保存されます。AtlHyper 自身の Namespace は書けません。
- ノードにまだ残っているログも、7 日前までさかのぼって集めます。Station に接続できない間は待ち、あとで止まったところから続けます。失われるのは、その間にノードから消えたもの（削除された Pod のログファイルなど）だけです。
- 1 行が 1 件のログになるので、スタックトレースは複数件に分かれます。レベルは、よくある形（JSON、`level=…`、klog、`[時刻] [レベル]`）で行に書かれている場合にだけ入ります。
- ログのページでは Namespace で探してください。サービス名がないためです。同じ理由で、AtlHyper がエラーログの増加を調べるときには数えません。
- 本文を見るには、Pod のログを直接見るときと同じく Operator 以上の権限が必要です（[権限レベル](#権限レベル)を参照）。Viewer に見えるのは件数だけです。Namespace を書く前に、そこのコンテナが何を出力しているかを確認してください。
- 有効にすると、Agent はノードの `/var/log/pods` も読み取り専用でマウントし、その Collector は root グループに入ります（これらのファイルが root グループのものだからです）。どこまで読んだかは、各ノードの `/var/lib/atlhyper-agent` に記録します。

もう一度設定すると、前の一覧は置き換わります。`--set agent.containerLogs.namespaces=null` でまた無効になります。

#### 入口のリクエスト

SLO のページには、入口でのリクエスト数・エラー・レイテンシが必要です。次の 3 種類は Station が自分で見つけます。どの名前空間にあってもかまいません。複数を使っている場合は、すべてから集めます。

| 入口 | 必要な作業 |
|------|------------|
| Traefik（k3s に付属するものを含む） | なし。メトリクスはデフォルトで有効です |
| コミュニティ版の ingress-nginx（RKE2 に付属するものを含む） | メトリクスを有効にします（下記）。なお、2026 年 3 月以降はメンテナンスされていません |
| Cilium の Gateway API | なし。内部の Envoy のメトリクスはデフォルトで有効です |

ingress-nginx はメトリクスが無効の状態でインストールされます。Helm チャートでインストールした場合：

```bash
helm upgrade ingress-nginx ingress-nginx --repo https://kubernetes.github.io/ingress-nginx --version <version> \
  --namespace ingress-nginx --reuse-values --set controller.metrics.enabled=true
```

マニフェストを直接適用した場合は、controller の引数に `--enable-metrics=true` を加え、名前が `metrics`、番号が 10254 のコンテナポートを追加します。「環境チェック」のページには、実際の名前を入れたコマンドが表示されます。

- ドメインは Ingress、HTTPRoute、Traefik の IngressRoute から読み取ります。
- Traefik はバックエンドを、いくつかの部分をつなげた 1 つの名前で記録します。Station はそれをクラスターの Service とルートに照らし合わせます。どれにも合わないもの、複数に合うものは「不明なバックエンド」と表示し、良し悪しは判定しません。
- Service の Pod が 1 つも残っていないとき、Traefik はその Service に数えずに 503 を返します。エラー率には表れないので、外部プローブを見てください。
- gRPC はエラーのときもステータスが 200 なので、入口では成功と数えられます。トレースから計算したサービスのエラー率が正しい値です。
- Traefik のレイテンシは 4 段階（0.1、0.3、1.2、5 秒まで）だけです。この場合の P95 は推定値で、ページにもそう表示します。段階だけで証明できるときに限り、遅いと判定します。段階を細かくすると正確になります。Traefik の Helm チャートでは `metrics.prometheus.buckets` を設定し、k3s では次を適用します：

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

入口の名前空間に NetworkPolicy がある場合は、Station の Pod からメトリクスのポートへの通信を許可してください。

#### データベースとキャッシュの読み取り専用アカウント

クラスター内の PostgreSQL、MySQL、MariaDB と、パスワード付きの Redis は自動で見つかりますが、それ自身のデータ（接続数、毎秒の処理数、ヒット率、サイズ、レプリケーション）を見るには読み取り専用アカウントが必要です。「ミドルウェア」ページで対象を開くと、3 つの手順がそのまま貼り付けられる形で表示されます。ここに書くのも同じ内容です。用意しなくても一覧には出て、ほかのデータにも影響しません。クラスター外のデータベースは対象外で、誰が使っているか、どれだけ遅いかをトレースから見られるだけです。

1. 管理者でログインし（レプリケーション構成ならプライマリに）、アカウントを作ります。`CHANGE_ME` は決めたパスワードに置き換えてください。英数字だけにするのが確実です。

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

Redis（すべてのインスタンスで一度ずつ。設定ファイルに書いていない場合は再起動後にもう一度）：

```
ACL SETUSER atlhyper on '>CHANGE_ME' resetkeys resetchannels -@all +info
```

Redis は作らずに今のパスワードを使うこともできます。その場合は次の手順で `username` の行を除きます。

2. Station のネームスペースの Secret に入れます。名前は `atlhyper-middleware` 固定です。キーは `<種類>.<ネームスペース>.<名前>.username` と `….password` で、種類は `postgresql`、`mysql`（MariaDB も同じ）、`redis`、名前は「ミドルウェア」ページに出ている名前です。暗号化された接続しか受け付けない場合は `….tls=true` を足します（暗号化のみで、証明書は検証しません）。

```bash
kubectl create secret generic atlhyper-middleware -n atlhyper \
  --from-literal='postgresql.shop.orders-db.username=atlhyper' \
  --from-literal='postgresql.shop.orders-db.password=CHANGE_ME' \
  --dry-run=client -o yaml | kubectl apply --server-side --field-manager=postgresql.shop.orders-db -f -
```

それぞれ自分の `--field-manager` を使うので、あとで 2 つ目を足しても 1 つ目は残ります。

これで完了です。再起動は不要で、2 分ほどでデータが出ます。ほかのデータは途切れません。あとでアカウントを変えるときも同じです。

- **見えるもの**：どの文も状態を見る権限だけで、テーブルやキーを読む権限はありません。`pg_monitor` と `PROCESS` では実行中の文が見えますが、AtlHyper は収集しません
- **アカウントの置き場所**：その Secret の中だけです。Station の Pod にマウントされるので、Station に Secret を読む権限は要りません。Master、データベース、API、ログには渡りません
- **パスワードの変更**：データベース側で変更したら、新しいパスワードで手順 2 をもう一度行います。Secret の更新を忘れると、それまでデータが出ていたものについて一度だけ通知します
- **書き間違い**：ネームスペースや名前の間違い、仮のパスワードのまま、前後の空白は「ミドルウェア」ページに出ます。間違っていても Station は起動します
- **やめるとき**：Secret からその項目を消し（すべてやめるなら `kubectl delete secret atlhyper-middleware -n atlhyper`）、データベースで `DROP USER` を実行します（Redis は `ACL DELUSER atlhyper`）。AtlHyper をアンインストールしてもこの Secret は残ります

```bash
kubectl patch secret atlhyper-middleware -n atlhyper --type=json -p '[
  {"op": "remove", "path": "/data/postgresql.shop.orders-db.username"},
  {"op": "remove", "path": "/data/postgresql.shop.orders-db.password"}]'
```

#### クラスター外のマシン

仮想マシン、物理マシン、開発機を、クラスターと並べて見られます。1 台ごとに CPU、メモリ、ディスク、ネットワーク、温度、ハードウェアの問題、ディスクがいつ満杯になるか、スクリプトが動いたか、Docker コンテナ、ログが分かります。データが届かなくなったとき、スクリプトが失敗したか動かなかったとき、コンテナが停止したときに通知します。そのマシンで動くアプリケーションが OpenTelemetry を使っていれば、選ぶとサービス、トレース、エラーも見られます。

1. 「インフラ」のページで「マシンを追加」を選びます。管理者の権限が必要です。名前と、どのクラスターの下で見るか、何を集めるか（システムログ、Docker コンテナ、ほかのログファイル）を決めます。
2. そのマシンにログインし、表示されたコマンドを実行します。

```bash
curl -fsSLo atlhyper-machine.sh https://atlhyper.example.com/machines/install.sh && sudo sh atlhyper-machine.sh --to https://atlhyper.example.com --token atlm_...
```

3. 最初のデータが届くと、ダイアログの表示が変わります。ふつうは 1 分以内です。

コマンドの中のアドレスは、いまブラウザーで AtlHyper を開いているアドレスです。`MASTER_PUBLIC_URL` を設定していればそちらを使います。ダイアログで変更できます。そのマシンから届くアドレスでなければならないので、`localhost` は使えません。接続するのはマシンから Master への向きだけで、マシンへ接続するものはありません。ポートを開ける必要はなく、ルーターの内側でも動きます。IP アドレスとポートでも、ドメイン名と同じように使えます。`http://` の場合、トークン、メトリクス、ログは途中で読めてしまうので、信頼できるネットワークの中だけで使ってください。

| | |
|---|---|
| 入るもの | AtlHyper Agent。プログラム 1 つ、systemd のサービス 1 つです。インターネットではなく Master からダウンロードし、チェックサムと照合します。中身は node_exporter と OpenTelemetry Collector のライブラリです。サービスはシステムユーザー `atlhyper-machine` で動き、コンテナを選ばないかぎり特権はありません。もう一つ、ふだんは動かず、更新のときだけプログラムを入れ替えるサービスがあります。[権限とポート](#権限とポート)を参照してください。ほかに、cron のスクリプト用の小さなコマンド `atlhyper-run` が入ります。もとからある node_exporter や Collector は使わず、変更もしません |
| 使う量 | ダウンロードは約 29 MB、ディスクは約 100 MB、メモリは約 25 MB です。アプリがどれだけ送っても、送信待ちがどれだけあっても、メモリは 250 MB を超えません。近づくと先にアプリからの受け取りを止め、マシン自身のメトリクスは最後まで残します。コンテナを選ぶと、調べる間は Docker 自身のメモリも増えます。1 GB のマシンで約 110 MB、大半はスワップでした。Master に届かない間は、送信待ちのために最大 300 MB のディスクを追加で使います。メトリクスが 200 MB で約半日分、ログが 100 MB です。コンテナを選ぶとさらに 300 MB、アプリのトレースを選ぶとさらに 150 MB です。インストール時には 800 MB の空きが必要で、コンテナを選ぶと 400 MB、アプリのトレースを選ぶと 200 MB 増えます |
| 送るもの | マシンのメトリクスを 15 秒ごとに送ります。数値と、システム・ディスク・ネットワークカード・使用量の多いプログラムの名前だけです（プログラムは[オフにできます](#何が使っているか)）。systemd タイマーが前回いつ動き、成功したかを約 1 分ごとに送ります。残りは選んだものだけです：システムログ（警告以上、すべて、または集めない）、Docker コンテナとそのログ、指定したログファイル。保存するログは 1 台につき 1 分あたり 1 MB までで、保存しなかった量はマシンのページに表示します |
| 読めるもの | システムログのために、サービスは `systemd-journal` グループに入ります。**ログファイルは、そのマシンでコマンドを実行した時に指定されていたものだけを読みます。** 一覧は root だけが変えられる `/etc/atlhyper-machine/files` に書かれ、コマンドが表示します。その横に誰かが置いた、別の場所を指すリンクはたどりません。指定するログファイルは、ほかのユーザーも読める必要があります。Debian と Ubuntu では、`adm` グループだけが読めるものでもかまいません。読めないものはマシンのページに表示します。指定する前からファイルにあった内容は送らず、指定した時から後に書かれたものだけを送ります。**コンテナにはずっと大きな権限が要ります：** サービスが Docker のソケットを使え、どのファイルも読めます。root と同じ大きさの権限です。避けたいときは「Docker コンテナ」のチェックを外してください。選んだことがある場合は、コマンドをもう一度実行すると権限を戻せますLinux 5.13 以降では、このサービスは起動時に、使わない場所へのアクセスも自分で閉じます（Landlock）。手元のファイルのうち読めるのは、指定したログファイルがあるディレクトリの中だけです。Docker のための特権を持っていても同じです。そのディレクトリが別のものに置き換わったときは、自分で一度だけ起動し直します。 |
| 必要なもの | systemd 235 以降の Linux（amd64 または arm64）、または Mac（下の「Mac の場合」を参照）。Master へ接続できること。時計が合っていること |
| 非対応 | Windows、Intel プロセッサーの Mac、macOS 12 以前の Mac、および Alpine など systemd のない Linux |

- **データが届かなくなったとき。** 5 分たつと通知します。電源を切っただけ、ネットワークが切れただけのときも同じです。外からは区別できません。同時に途絶えた複数のマシンは 1 件にまとめます。ときどき電源を切るマシンは「このマシンはふだん電源を切ることがある」をオンにすると、記録だけになります。Master や Station が止まっていた時間は数えません。
- **しばらく Master に届かないとき。** マシンがデータをためておき、つながってから送ります。例外が 1 つあります。Master の手前のプロキシが、429・502・503・504 以外のコードを自分で返す場合です。Cloudflare のトンネルが切れたときの 530 がその例です。Agent はそれを最終的な答えとして扱うため、その間のデータは失われます。
- **集めるものを変える。** マシンのページか、「設定」の「クラスター」にあるそのマシンのメニューで「集めるものを変更」を選びます。マシンが 1 分以内に自分で切り替えます。ファイルを減らすだけならこれで終わりです。ファイルを増やすときと、コンテナのように追加の権限が必要なときは、マシンで `sudo /opt/atlhyper-machine/bin/atlhyper-agent update` を実行するようページに表示します。アドレスとトークンは今のものをそのまま使い、インストールスクリプトは確かめてから実行します（[権限とポート](#権限とポート)を参照）。
- **更新。** Master をアップグレードすると、マシンのページと「設定」の「クラスター」に、各マシンのバージョンと新しい版の有無が表示されます。管理者が「更新」を押すと、マシンが自分でダウンロードし、署名を確かめて入れ替えます。止まるのは数秒で、未送信のデータは残ります。3 分以内に新しい版からメトリクスが届かなければ、自動で元の版に戻り、理由がページに表示されます。「すべて更新」は 1 台が成功してから次へ進み、失敗したらそこで止まります。「自動更新」を有効にすると、Master のアップグレード後にマシンが 1 台ずつ自分で更新します。初期状態では無効です。Master が持つ版に署名がない場合（自分でビルドしたイメージなど）は、そのマシンで `sudo sh atlhyper-machine.sh --update` を実行してください。この方法はいつでも使えます。以前に入れたマシンでは、これを一度実行すると Web から更新できるようになります。
- **以前に入れたマシン** では、いくつかのプログラムとサービスが動いています。そのままでも動きます。マシンのページに出るコマンドを 1 回実行すると 1 つにまとまります。未送信のデータとログの読み取り位置は引き継ぐので、失われることも二重に送ることもありません。古いサービスとプログラムは取り除きます。
- **systemd タイマーのスクリプト** は、何もしなくても表示されます。前回いつ動き、成功したかが分かります。所要時間と終了コードは分かりません。システム付属のタイマーはまとめてたたみ、失敗したときだけ表示します。
- **cron のスクリプト** は、コマンドの前に `/usr/local/bin/atlhyper-run`、名前、`--` を付けると表示されます。スクリプトは変えなくてよく、出力も終了コードも元のままです。root 以外のユーザーで動かす場合は、先に `sudo atlhyper-run --allow <ユーザー>` を 1 回実行します。

```
0 * * * * /usr/local/bin/atlhyper-run sync-orders -- /srv/sync-orders.sh
```

- **スクリプトが失敗した、動かなかった。** どちらも通知します。普段の間隔は直近の実行から推定し、3 回動き、1 日見てから判断します。予定の時刻から普段の間隔の半分（最短 10 分、最長 6 時間）待っても動かなければ、動かなかったとみなします。間隔がばらばらなものや月に 1 回のものは判断せず、マシンが止まっていた時間は数えません。スクリプトのメニューから通知を止められます。
- **コンテナが停止した。** 普段ずっと動いているコンテナが停止し、5 分たっても起動せず、削除もされていないときに通知します。Docker Compose のものは 10 分、ほかは 1 日動いていれば、普段ずっと動いているものとみなします。自分で終了したのか、誰かが止めたのかは、外からは同じに見えます。使い切りのもの、名前のないもの、グループごと停止したもの、マシンの再起動後に起動しないものは知らせません。
- **ログ。** 「ログ」のページの右上でマシンを選びます。Pod のログと同じく「運用担当」以上の権限が必要で、監査ログに残ります。「エラーログがいつもより多い」の検知は、クラスター外のマシンを対象にしません。
- **トークンを新しくする。** 「設定」の「クラスター」でそのマシンのメニューを開き、「トークンを新しくする」を選んでから、新しいコマンドをマシンで実行します。古いトークンはすぐに使えなくなります。トークンでできるのはその 1 台のデータを送ることだけで、何も読めません。
- **Master のアドレスが変わったとき。** 新しいアドレスでコマンドをもう一度実行します。トークンを新しくすると、そのコマンドが表示されます。ダウンロードはやり直さず、送信待ちのデータは新しいアドレスへ送ります。
- **取り除く。** マシンで `sudo sh atlhyper-machine.sh --remove` を実行すると、AtlHyper Agent だけを取り除きます。ご自分で入れた node_exporter や Collector は動いたままで、ファイルにも触れません。`atlhyper-run` だけは、cron のスクリプトがまだ使っている間は残します。なくなるとそのスクリプトが動かなくなるためです。どのファイルかはコマンドが表示します。AtlHyper では、そのマシンのメニューから「取り消して外す」を選びます。保存済みのメトリクスとログは、ほかと同じ期限まで残ります。

**Mac の場合。** Apple シリコンと macOS 13 以降が必要です。コマンドは同じで、システムを選ぶ必要はありません。

| | Mac の場合 |
|---|---|
| 見られるもの | 機種、CPU、メモリ、この 2 つを使っているプログラム、ディスク、ネットワーク、その Mac が報告する場合は温度、選んだログファイル。メモリと CPU 温度は値だけを表示し、高いかどうかは判定しません。macOS ではふだんから高いためです |
| 集められないもの | システムログ、スクリプト、Docker コンテナ、アプリのトレース。プログラムごとのディスクの読み書き、メモリの圧迫、ディスクの稼働時間と待ち時間、ネットワークカードの切断回数も、macOS にはありません |
| マシンに入るもの | プログラムは `/opt/atlhyper-machine`、設定は `/etc/atlhyper-machine`、データは `/var/db/atlhyper-machine` と `/var/db/atlhyper-machine-run`、自身のログは `/var/log/atlhyper-machine`。launchd のサービスが 2 つ（`atlhyper-machine-agent` と `atlhyper-machine-update`）。プログラムを動かすユーザー `_atlhyper`（ログインはできません） |
| メモリ | launchd では systemd のような上限を設定できません。プログラムが自分で抑え、現在の使用量をマシンのページに表示します |

1. **入れる。** コマンドを「ターミナル」に貼り付け、その Mac のパスワードを 1 回入力します。最後に `Done: the AtlHyper Agent is installed` と出れば完了です。
2. バックグラウンド項目が追加されたと macOS が知らせます。それが Agent です。「ログイン項目」でオフにしないでください。
3. **更新。** Linux と同じく、マシンのページで「更新」を選びます。
4. **取り除く。** `sudo sh atlhyper-machine.sh --remove` を実行し、AtlHyper で「取り消して外す」を選びます。

ログは `/Users/Shared` の下に置くのがいちばん簡単です。macOS は「書類」「デスクトップ」「ダウンロード」と外付けディスクを、バックグラウンドのプログラムに読ませません。そこにあるログを集めるには「システム設定 → プライバシーとセキュリティ → フルディスクアクセス」で「+」を選び、⌘⇧G を押して `/opt/atlhyper-machine/bin/atlhyper-agent` を入力します。更新のあとに届かなくなったら、もう一度追加してください。FileVault がオンの Mac は、再起動のあと誰かがロックを解除するまでデータを送りません。

**マシンで動くアプリケーション。** マシンを追加するとき、またはあとから「アプリのトレース（OpenTelemetry）」にチェックを入れます。マシンは 4318（HTTP）と 4317（gRPC）で OpenTelemetry を受け取ります。どちらかが使用中なら 14318 と 14317、それも使用中なら 24318 と 24317 になり、正しい番号はコマンドとマシンのページに表示します。待ち受けるのは 127.0.0.1 と、Docker がこのマシンに付けたアドレスだけで、外部には開きません。アプリに必要なのは環境変数 3 つだけで、AtlHyper のアドレスもトークンも要りません：

```bash
# マシンで直接動かす場合
export OTEL_SERVICE_NAME=orders
export OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318
export OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf

# docker run の場合
docker run --add-host=host.docker.internal:host-gateway \
  -e OTEL_SERVICE_NAME=orders \
  -e OTEL_EXPORTER_OTLP_ENDPOINT=http://host.docker.internal:4318 \
  -e OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf \
  your-image
```

```yaml
# Compose の場合
services:
  orders:
    extra_hosts: ["host.docker.internal:host-gateway"]
    environment:
      OTEL_SERVICE_NAME: orders
      OTEL_EXPORTER_OTLP_ENDPOINT: http://host.docker.internal:4318
      OTEL_EXPORTER_OTLP_PROTOCOL: http/protobuf
```

- **コンテナからつながらないとき** は、マシンのファイアウォールが原因かもしれません。ufw の場合：`sudo ufw allow proto tcp from 172.16.0.0/12 to 172.17.0.1 port 4317,4318`。
- **見えるもの。** サービス一覧、依存関係マップ、トレース、エラー、ログに、動いているマシンの名前と一緒に出ます。複数のマシンで動いていても 1 つのサービスです。クラスター内のサービスとの呼び出しは、どちらの方向もつながって見えます。Pod、リリース、再起動はありません。数値は誰でも見られます。トレースとログの中身には、クラスター内のサービスと同じく閲覧者以上の権限が必要です。
- **クラスターのものとは混ざりません。** アプリが自分をどう名乗っても、マシンのサービスとクラスター内の同名のサービスは必ず別のものです。名前空間は `_outside` で始まります。
- **量。** 保存するのは 1 台につき 1 分あたり、トレース 5 MB（約 1 万スパン）、メトリクス 1 MB、アプリが送るログ 1 MB まで（圧縮前）、サービスは 50 個までです。保存しなかった量はマシンのページに表示します。メトリクスはアプリのもの（リクエスト、データベースの接続プール、ランタイム、AI モデルの呼び出し）だけを受け取ります。
- **通知。** リクエストの失敗や遅延は、クラスター内と同じように検知します。マシン自体からデータが来なくなったときは、マシンについて 1 件だけ通知し、その上のサービスについては別に通知しません。

マシンはノードではないので、クラスターの合計には入りません。ノードにはすでに Agent があるため、この作業は要りません。

#### 何が使っているか

ノードとマシンのページに、CPU・メモリ・ディスクを最も使っているプログラムが並びます。今の状態のほか、グラフで指した時点のものも見られます。これらのインシデントには、始まった時点で主に何が使っていたかも表示します。

- **取るのは名前だけです。** プログラムやスクリプトの名前と、それが動いているサービスやコンテナの名前です。コマンドの引数は一切取りません。パスワードが含まれることがあるためです。ノードでは、すべての Pod をまとめて 1 行にします。
- **見られる人。** 1 Viewer 以上です。[権限レベル](#権限レベル)を参照してください。
- **オフにするには。** 既定ではオンです。クラスター外のマシンでは、そのページで「集めるものを変更」を選びます。1 分以内に切り替わり、コマンドの実行は不要です。クラスターのノードでは `agent.programUsage.enabled=false` を設定します。以後、プログラムの情報は読み取りません。保存済みのものは、ほかのメトリクスと同じ期限で削除します。

#### サイズ

全体で CPU 1 コア、メモリ 2.7 GiB を要求し、ノードごとに CPU 70m と 128 MiB、ボリュームは合計 21 GiB です。テレメトリーなしでは 0.3 コア、192 MiB、1 GiB です。`size=small` を付けると、要求は CPU 0.23 コア、メモリ 0.7 GiB、ノードごとに CPU 20m と 88 MiB になります。ボリュームは変わりません。

| お使いのマシン | 選ぶもの | 意味 |
|----------------|----------|------|
| メモリ 4〜8 GB のマシンが 1 台か数台。Pod は約 500、サービスは数十まで | `--set size=small` | すべてを 1 台で動かしても、使うのは合計で最大 2.8 GiB |
| Station を動かすマシンに 16 GB 以上。Pod は 3,000 まで | 既定のまま | Station だけで最大 11.5 GiB まで使うことがあり、そのほとんどは ClickHouse と Collector の分 |
| それより多い Pod | 既定のまま、上限を上げる | 下の 2 つ目の表を参照 |

2 GB のマシンでは足りません。模擬クラスターで測ったところ、Pod 120・トレースを送るサービス 20 のとき、Master は最大 87 MB、`station` コンテナーは 43 MB でした。Pod 500・サービス 50 では 90 MB と 107 MB です。ClickHouse と Collector は、これほど小さなマシンではまだ測っていません。`size=small` が置き換えるのは、変更していない値だけです。`--set size=` で既定に戻ります。

実際の使用量は、アプリケーションが送るデータの量で決まります。4 ノード、約 180 Pod のクラスターで、インストールして間もなく、アプリケーションがまだデータを送っていないとき、各プログラムのメモリは Master 38 MiB（当時はまだ Web UI を提供しておらず、いまは約 4 MiB 増えます）、Station 306 MiB、Agent は 1 つにつき 42 MiB でした。その後 9 つのアプリケーションのサービスをつないだ状態で `kubectl top`（ファイルのキャッシュも数えます）を 1 回見たところ、Station は約 620 MiB（`station` 56、`collector` 194、`clickhouse` 373）、Agent は 1 つの名前空間のコンテナのログも集めていて 50〜70 MiB でした。おおよその値と考えてください。Agent が kubelet を読むようになったのはこのあとで、1 つにつき 10 MiB ほど増える見込みです。アプリケーションのデータを渡すのにかかる負荷は小さく、毎秒 5,000 スパンで CPU 1 コアの約 5%、メモリは全体で 90 MiB でした（1 台のマシンで 1 回測ったものです）。毎秒数千スパンの場合は `station.clickhouse.resources` と `station.collector.resources` を増やしてください。

クラスターの規模ごとの `station` コンテナと Master のメモリ：

| クラスターの Pod 数 | `station.resources.limits.memory` | `master.resources.limits.memory` | 計測結果 |
|---------------------|---------------------------------|--------------------------------------|----------|
| 3,000 まで | `512Mi`（デフォルト） | `512Mi`（デフォルト） | 3,000 Pod のとき、`station` コンテナは 384 MiB、Master は 512 MiB で動作しました |
| 6,000 | `1Gi` | `1Gi` | 上限なしでの `station` コンテナの最大は 944 MB。Master は 512 MiB で動作しましたが、余裕はほとんどありません |
| 10,000 | `2Gi` | `1Gi` | 1 GiB では `station` コンテナが強制終了されました。上限なしでの最大は `station` コンテナが 1,574 MB、Master が 795 MB |

v3（`station` コンテナのプログラムは、v3 では Agent でした）を使い、テレメトリーなしの模擬クラスターで、規模ごとに 1〜2 分計測した値です。テレメトリーを使うと使用量は増えますが、どれだけ増えるかは計測していないため、余裕を持たせてください。`GOMEMLIMIT` は上限の 90% に設定され、上限を変えると一緒に変わります。

#### 権限とポート

**Station にできること。** 表示するすべてのオブジェクトを Secret の中身も含めて読み取れ、デフォルトではワークロードの再起動・スケール・変更、Pod の削除、ノードの cordon もできます。`station.rbac.readOnly=true` で変更の権限を、`station.rbac.readSecrets=false` で Secret を読む権限を外せます。権限は Pod 全体に付くので、中の Collector も同じ権限を持ちます。ClickHouse は持ちません。Agent は専用のアカウントを持ち、kubelet の使用量だけを読み取れます。トークンを受け取るのは Agent の Collector だけで、接続先も自分のノードの kubelet だけです。

**Master がクラスター外のマシンにさせられること。** 何を集めるかは Master が指示します：システムログ、コンテナ、ログファイル、アプリケーションのデータです。ただし、インストール時に与えた権限の範囲に限られます。ログファイルは、そのマシンでコマンドを実行した時に指定されていたものだけです。Agent は root だけが変えられる一覧と照らし合わせるので、Master が乗っ取られても、ほかのファイルは読ませられません。コンテナを選んだ場合はすべてのコンテナのログ、システムログを選んだ場合はその全体が対象になります。もう一つ、AtlHyper Agent を新しい版に入れ替えるよう指示できます。それ以外は何もできません。コマンドを送る手段はなく、ほかのプログラムを実行させることもできません。入れ替えるのはマシン上の別のサービスです。root で動きますが、ふだんは動いておらず、ネットワークも引数も使いません。判断の根拠は署名だけです。公開鍵はプログラムに組み込まれ、秘密鍵は私たちのリリース用パイプラインにしかありません。ダウンロードされたプログラムをまず root だけが書ける場所にコピーし、そのコピーを確かめます。署名のないもの、改変されたもの、別の種類のマシン向けのもの、入っているものより新しくないものには入れ替えません。そのため、Master やマシン上の特権のないサービスが乗っ取られても、できるのは私たちが公開した新しい版に入れ替えることまでです。これが不要な場合は、インストール時のコマンドに `--no-remote-updates` を付けてください。そのサービスは入らず、更新はマシン上のコマンドだけになります。`--remote-updates` を付けて一度実行すると、再び有効になります。**インストールスクリプト**も Master から届き、root で動きます。最初に入れるときは、マシンにまだ確かめる手段がないので、その時点では Master を信頼していることになります。2 回目以降は `sudo /opt/atlhyper-machine/bin/atlhyper-agent update` を使います。入っているプログラムがスクリプトを取得し、同じ署名を確かめ、署名が正しく、入っているプログラムより古くない場合だけ実行します。スクリプトには各プログラムのチェックサムが書かれているので、ダウンロードするプログラムも確かめられます。次の 3 つの場合、ページに出るのはスクリプトをダウンロードするコマンドで、最初と同じく何も確かめません：Master のスクリプトに署名がない（自分でビルドしたイメージなど）か、マシンのプログラムより古いとき、マシンのプログラムがこの機能より前のものか、署名に使われた鍵を知らないとき、新しいトークンを発行したとき。ふだん短いコマンドが出ていたマシンで急にダウンロードするほうに変わったら、理由を確かめてから実行してください。

**接続できる場所。** Web UI と API を提供する Master のポート（8080）には、クラスター内のどの Pod からも、公開したあとは外からも接続できます。何を見られ、何をできるかは、サインインしている人によって決まります。[クラスター外のマシン](#クラスター外のマシン)も、同じポートの `/ingest` にメトリクスとログを送ります。1 台ごとに専用のトークンがあり、それ以外のことはできません。Station の報告を受け取るポート（8081）に接続できるのは、NetworkPolicy により Station だけです。アプリケーションのデータは Agent に送られます（下を参照）。Station で開いているのはテレメトリーを受け取る 2 つのポート（4317 と 4318）だけで、クラスター内のどの Pod からも認証なしで送れます。ただし、クラスターのネットワークプラグインが NetworkPolicy に対応している場合にだけ有効です。

**ClickHouse** にはパスワードがなく、Station の Pod の中だけで待ち受けます。この Pod に `kubectl exec` を実行できる人は、すべてのトレース・ログ・メトリクスを読めます。

**Agent** はノードのネットワークを使います。2 つのポート（19133、19888、19317、19318）はループバックアドレスだけで待ち受けます。アプリケーションのデータを受け取る 2 つ（19317、19318）はノードのアドレスで待ち受けるので、同じネットワークのマシンならどれでも接続を試せます。ネットワークポリシーでは守れないため、Agent 自身が接続元を確かめます。受け付けるのはそのノード自身とその上の Pod だけで、サインインはありません。ほかのノードを含め、それ以外からの接続は 1 バイトも読まずに切ります。ポートは `agent.ports` で変更でき、`agent.applications.route=station` にするとこの 2 つは開きません。

ノードの `/proc`、`/sys` とファイルシステムは読み取り専用でマウントし、Agent は root では動きません。[コンテナのログを集める](#コンテナのログを集める)場合は、ログファイルが属する root グループに入ります。Agent は起動時に、使わない場所へのアクセスを自分で閉じます（Landlock。Linux 5.13 以降に含まれる機能）。ノード上で読めるのは `/proc`、`/sys` とコンテナのログだけになり、Agent が乗っ取られてもほかのファイルは読めません。閉じられたかどうかは、最初のログに出ます。カーネルにこの機能がない場合もそのまま動きますが、その状態でコンテナのログを集めていると、このグループが読めるノード上のほかのファイルも読めます。`agent.nodeExporter.enabled=false` にして自分の node_exporter を使う場合、ノードのファイルシステムはまったくマウントしません。

#### バックアップ

アップグレードの前に毎回実行してください。

```bash
kubectl -n atlhyper exec deployment/atlhyper-controller -- ./atlhyper-controller backup /app/data/backups/<name>
kubectl -n atlhyper exec deployment/atlhyper-controller -- tar czf - -C /app/data/backups <name> > atlhyper-<name>.tar.gz
kubectl -n atlhyper get secret atlhyper-secrets -o yaml > atlhyper-secrets.yaml
```

Master は動いたままで構いません。バックアップにはユーザー、設定、インシデント、監査ログが入り、ClickHouse のテレメトリーは入りません。書き込み先は Master 自身のボリュームです。ボリュームを失うとバックアップも失われるため、2 行目で手元のマシンにコピーします。`/tmp` には書かないでください。Pod が入れ替わると空になります。キーはバックアップに含まれず、キーがないと保存済みの認証情報を復号できません。3 行目はキーをそのまま読める形で保存するので、ファイルは安全に保管してください。古いバックアップは自動では削除されず、`<name>` は毎回新しい名前にします。

#### アップグレード

v3 からの場合は、先に [v3 からのアップグレード](#v3-からのアップグレード)を読んでください。

```bash
git pull
helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values
```

アプリケーションの送り先のアドレスは、バージョンが変わっても同じです。`agent.applications.route` を `station` から `agent` に途切れずに切り替えるには、2 回に分けます。まず `prepare` にして、`kubectl -n atlhyper rollout status daemonset atlhyper-agent` が完了するまで待ち、次に `agent` にします。1 回目で各ノードのポートを開き、2 回目は Service だけを変えます。1 回で切り替えることもできますが、ノードの Agent が入れ替わるまで、そのノードのアプリケーションは送れません。`station` に戻すのは 1 回で済みます。

`git pull` のあとは、チャートが新しいバージョンを使います。自分で `image.tag` を指定した場合はその値が残るため、`--set image.tag=<new-tag>` を付けるか、`--set image.tag=` でチャートのバージョンに戻してください。

**Station が再起動する間も、Agent に空きがあるうちは失われません。** アップグレードでは普通、Station が再起動します。4 ノードのクラスターで Station の Pod を削除し、別のノードで起動し直したときは約 13 秒でした。イメージの取得から始まる場合はもっとかかります。ノードと Pod のメトリクスは Agent がメモリに最大 15 分ためておき、あとで送ります。アプリケーションのデータもためておきます。メモリの上限が既定の 512 MiB の場合で 1 ノードあたり約 5 万スパン、`size=small` ではそれより少なくなります。いっぱいになると、SDK が送り直すことになります。コンテナのログを集めている場合、ログはノードのファイルの中で待っています。

**Agent が再起動する数秒の間**、そのノードのアプリケーションは送れません。届くかどうかは、SDK が送り直すかどうかによります。Station がない間に Agent も再起動すると、ためていた分は失われます。

**ClickHouse に書き込めないとき**（ボリュームがいっぱいのときなど）、Station は受け取ったデータをメモリに置き、最大 1 日のあいだ書き込みを試み続けます。待ち行列がいっぱいになると、それ以上は受け取らず、送信元が送り直すことになります。ノードと Pod のメトリクスは Agent が最大 15 分ためておき、コンテナのログはノードのファイルの中で待ち、アプリケーションのデータは Agent がいっぱいになるまでためておき、そのあとは SDK が送り直す間だけ待ちます。SDK はバックグラウンドで送るので、アプリケーションのリクエストは遅くなりません。アプリケーションを止めるときに数秒長くかかることがあるだけです。いつからデータがないかは、Web UI の上部にある、データの新しさの表示で分かります。ClickHouse が復旧すると、直近 1 日に失われた量もそこに出ます。

**Master の再起動中は Web UI を開けません。** データベースの都合で Master は 1 つしか動かせないため、古い Master を止めてから新しい Master を起動します。すでに開いている画面は接続が切れたことを表示し、つながると自動で元に戻ります。

**変わらないもの。** キーとボリュームです。チャートは既存の Secret を読み込み、見つからないときは新しいキーを生成せずにレンダリングを失敗させます。次の値は最初のインストール後に変更できません：リリース名（ボリュームと Secret の名前に使われます）、`clusterId`、`admin.username`、`station.retention`、ボリュームの StorageClass。

**データベースを変更する前のバックアップ。** 新しいバージョンでテーブルの変更が必要なとき、Master はまず自分のボリュームの `/app/data/before-upgrade-v<元のスキーマのバージョン>-<時刻>` にバックアップを書き、7 日以内のものはすべて、それより古いものは合わせて 2 つになるまで残します。[バックアップからの復元](#バックアップからの復元)で使えます。空きが足りないときは、古いものから削除します（最新の 1 つは削除しません）。それでも足りなければ、データベースを変更せず、起動もしません。必要な容量はエラーに出ます。ボリュームと一緒に失われるので、自分で取る[バックアップ](#バックアップ)の代わりにはなりません。

**MCP エンドポイントを使っていた場合**、場所が変わりました。専用のポート（`MASTER_MCP_PORT`）はなくなり、外部の認可サーバー（`MASTER_MCP_OAUTH_*`）も使いません。これらの変数は効果がなくなり、設定が残っていると Master がログに書きます。`MASTER_MCP_ENABLED=true` と `MASTER_PUBLIC_URL` を設定し、クライアントのアドレスを `<MASTER_PUBLIC_URL>/mcp` に変えてください。以前のポートのために作った Service、ルート、ホスト名は不要です。認可サーバー経由でつないでいた人は、もう一度接続する必要があります（[Claude の接続](#claude-の接続mcp)）。サービスアカウントのトークンはそのまま使えます。

**OpenID Connect でログインしている場合**、`MASTER_OIDC_PROVIDER_ID` があるバージョンではリダイレクト URI が変わっています。アップグレードの前に、プロバイダーに新しい URI を追加し、`MASTER_PUBLIC_URL` を設定してください。方法は[外部アカウントでのログイン](#外部アカウントでのログイン)にあります。両方が正しくなるまで、この方法ではログインできないか、Master が起動しません。`MASTER_OIDC_REDIRECT_URL` と `MASTER_OIDC_COOKIE_SECURE` は使われなくなりました。issuer が同じなら、これまでのアカウントはそのまま認識され、[メンバー一覧](#メンバーとパスワード)に載ります。事前に承認したメールアドレスも一覧に入ります。承認待ちだった人は入らないので、メールアドレスを追加してください。同じメールアドレスのアカウントが複数あるときは、1 つだけがそれを引き継ぎます。外部アカウントがパスワードのアカウントより優先され、その中では最後にログインしたものです。`MASTER_OIDC_ALLOWED_EMAILS` と `MASTER_OIDC_ALLOWED_DOMAINS` は効果がなくなり、入れる人は一覧だけで決まります。

**アカウント名とパスワードでログインしていた人**は、[メンバー一覧](#メンバーとパスワード)より前に作られたアカウントでも、これまでどおりログインできます。当時入力されたメールアドレスは誰も確かめていないため、そのままではログインにも確認コードにも使えません。メール送信を設定したら、本人が **マイアカウント** で一度確認するか、別のものに変えてください。まだ確認していない人は **設定 → メンバー** でわかります。

**ボリュームを大きくする。** StorageClass が対応していれば大きくできます。小さくはできません。Master のボリュームは `master.persistence.size` です。

```bash
kubectl get storageclass    # ALLOWVOLUMEEXPANSION が true であること
helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values \
  --set station.clickhouse.persistence.size=40Gi
```

**新しいトークン。** **設定 → クラスター**でクラスターのトークンを再発行したら、Secret に書き込んで Station を再起動します。`helm rollback` は Secret もそのリビジョンに戻します。トークン変更より前に戻した場合は、新しいトークンをもう一度書き込んでください。

```bash
kubectl -n atlhyper patch secret atlhyper-secrets -p '{"stringData":{"AGENT_MASTER_TOKEN":"<new-token>"}}'
kubectl -n atlhyper rollout restart statefulset/atlhyper-station
```

#### v3 からのアップグレード

v3 では、いまの Station の仕事をクラスターごとに 1 つの Agent が受け持ち、Collector、ClickHouse、node_exporter はそれぞれ別の Pod でした。アップグレードすると、これらは 1 つの Station と、各ノードの Agent に置き換わります。Agent は専用のアカウントで、自分のノードの kubelet から各 Pod の使用量を読み取ります。

- **残るもの：** ユーザー、設定、インシデント、監査ログ。アプリケーションがデータを送る先のアドレスは同じなので、アプリケーションの変更は不要です。
- **空から始まるもの：** トレース・ログ・メトリクスと、SLO の履歴のように、画面がそこから計算しているもの。古いボリュームは削除されず、使われもしません。使い続ける方法は手順 4 にあります。外部の ClickHouse を使っている場合、この点は変わりません。
- **なくなるもの：** Service の `atlhyper-clickhouse` と `atlhyper-node-exporter`、ノードのポート 9100。Grafana や Prometheus など、これらを読んでいるものがあれば、先に別の取得元に切り替えてください。Service の `atlhyper-web` もなくなります。Web UI は Master が `atlhyper-controller` のポート 8080 で提供します。チャートが作る Ingress や HTTPRoute は自動で切り替わりますが、自分で作ったものはそこに向けてください。
- **変更が必要なもの：** OpenID Connect でログインしている場合はリダイレクト URI。[アップグレード](#アップグレード)を参照してください。

**1. クラスターを確認します。** Kubernetes 1.29 以降と、もう 1 つのテレメトリー用ボリューム（デフォルトで 20 GiB）の空きが必要です。

**2. バックアップを取ります。** 方法は[バックアップ](#バックアップ)にあります。バックアップがないと v3 には戻せません。

**3. 設定をファイルに保存して直します。**

```bash
helm get values atlhyper --namespace atlhyper -o yaml > my-values.yaml
```

`image.tag` とすべての `imageTag` を消します。Station のイメージには v3 のタグがありません。次に、名前の変わった設定を新しい名前に直します。

| v3 | v4 |
|----|----|
| `controller.*` | `master.*` |
| `agent.*` | `station.*` |
| `collector.*` | `station.collector.*` |
| `collector.scrape.kubelet` | `agent.kubelet.enabled`：各ノードの Agent が自分のノードの kubelet を読むようになりました |
| `clickhouse.*` | `station.clickhouse.*` |
| `clickhouse.retention` | `station.retention` |
| `clickhouse.nodeSelector`、`clickhouse.tolerations`、`clickhouse.affinity` | `station.nodeSelector`、`station.tolerations`、`station.affinity` |
| `collector.nodeSelector`、`collector.tolerations`、`collector.affinity` | `station.nodeSelector`、`station.tolerations`、`station.affinity` |
| `nodeExporter.*` | `agent.nodeExporter.*` |
| `collector.image` | `none`：Collector は Station のイメージに入っていて、取得するイメージが 1 つ減ります。v3 より後のバージョンで `station.collector.image` を設定していた場合も消してください。残っているとアップグレードは止まり、理由を表示します |
| `nodeExporter.image`、`nodeExporter.resources` | `none`：Agent のコンテナは 1 つで、ノードを自分で読み取ります。上限は agent.collector.resources の下に書きます |
| `nodeExporter.existingService.namespace`、`nodeExporter.existingService.name` | `agent.nodeExporter.existingAddress`：Service ではなくアドレスを書きます（[上](#すでにある-node_exporter-を使う)を参照） |
| `web` とその下のすべて | `none`：Web UI は Master の一部になったので、書く必要はありません |

Collector、ClickHouse と以前の Agent は 1 つの Pod になったので、`nodeSelector` も 1 つだけです。ほかの設定の名前は変わりません。直し忘れがあっても、アップグレードはクラスターを変更する前に止まり、古い名前と新しい名前をすべて表示します。

**4. 古いトレース・ログ・メトリクスを残したい場合だけ：** ファイルに次の行を加え、古い ClickHouse を止めます。2 つの ClickHouse が同じボリュームを同時に開かないようにするためです。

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

**5. アップグレードします。**

```bash
git pull
helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-values -f my-values.yaml
kubectl -n atlhyper get pods --watch
```

Station の準備ができるまで、テレメトリーは受け取れません。次からのアップグレードは、また[アップグレード](#アップグレード)の短いコマンドで行います。

**6. 古いボリュームを削除します。** 中のデータも v3 に戻ることも、もう必要ないと確かめてからにしてください。元には戻せません。手順 4 で使い続けている場合は飛ばします。

```bash
kubectl -n atlhyper delete pvc data-atlhyper-clickhouse-0
```

**Argo CD の場合**は、Application の設定を直し、prune を付けて同期します。付けないと v3 の Agent が動き続け、Station と一緒に報告します。古いボリュームを残したい場合は、先に prune の対象から外しておきます。

```bash
kubectl -n atlhyper annotate pvc data-atlhyper-clickhouse-0 argocd.argoproj.io/sync-options=Prune=false
```

**v3 に戻す。** v4 が更新したデータベースでは v3 の Master は起動しないため、手順 2 のバックアップを復元します。[バックアップからの復元](#バックアップからの復元)のとおりに進め、最後のコマンドの代わりに次の 2 つを実行してください。バックアップより後に記録されたもの（インシデント、設定、ユーザー）は失われます。古いボリュームが残っていれば、v3 はその中のトレース・ログ・メトリクスをまた読めます。アップグレード後に Station が受け取ったものは、v3 が使わないボリューム `atlhyper-station-data` に残ります。

```bash
helm history atlhyper --namespace atlhyper                # APP VERSION を見て、最後の v3 のリビジョンを探す
helm rollback atlhyper <revision> --namespace atlhyper
```

#### バックアップからの復元

```bash
kubectl -n atlhyper scale deployment/atlhyper-controller --replicas=0    # 先に Master を止める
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
kubectl -n atlhyper logs atlhyper-restore    # 成否はここに出る
kubectl -n atlhyper delete pod atlhyper-restore
kubectl -n atlhyper scale deployment/atlhyper-controller --replicas=1    # 古いバージョンに戻すときは、代わりに helm rollback を実行
```

元のデータベースは `/app/data/before-restore-<時刻>` に移されます。問題がないと確認できたら削除して構いません。新しいバージョンがスキーマを更新したデータベースでは、古いバージョンは起動しません。その場合は `helm rollback` だけでは足りず、先にアップグレード前のバックアップを復元します。バックアップ時点で終わっていなかった変更プランは、時間が経ちすぎている場合は自動では続行せず、人が確認するよう印を付けます。自動同期の Argo CD アプリケーションで管理している場合は、復元の間は同期を止めてください。止めないと Master が再び起動します。クラスターの外にしかないバックアップは、Master を止める前にボリュームに戻しておきます。

```bash
kubectl -n atlhyper exec -i deployment/atlhyper-controller -- sh -c 'mkdir -p /app/data/backups && tar xzf - -C /app/data/backups' < atlhyper-<name>.tar.gz
```

#### Argo CD などチャートをレンダリングするだけのツール

既存の Secret を読めないため、`secrets.existingSecret` が必須です。Secret を一度だけ作成します。

```bash
kubectl -n atlhyper create secret generic atlhyper-keys \
  --from-literal=MASTER_ADMIN_PASSWORD="$(openssl rand -hex 12)" \
  --from-literal=MASTER_JWT_SECRET="$(openssl rand -hex 32)" \
  --from-literal=MASTER_ENCRYPTION_KEY="$(openssl rand -hex 32)" \
  --from-literal=AGENT_MASTER_TOKEN="atlk_$(openssl rand -hex 32)"
```

チャートは自分で用意した Secret の中身を見られないため、変更しても Pod は古い値のままです。変更したら再起動してください。

```bash
kubectl -n atlhyper rollout restart deployment,statefulset -l app.kubernetes.io/instance=atlhyper
```

#### 同じクラスターにもう 1 つインストールする

たとえば、いま使っているものの横で新しいバージョンを試す場合です。専用の Namespace と `clusterId` を指定し、Agent のポートも変えてください。1 つのノードで同じポートを使える Pod は 1 つだけなので、変えないと 2 つ目の Agent は `Pending` のままになります。

```bash
helm install atlhyper ./deploy/helm/atlhyper \
  --namespace atlhyper-two --create-namespace \
  --set clusterId=my-cluster-two \
  --set agent.ports.health=19233 \
  --set agent.ports.selfMetrics=19988 \
  --set agent.ports.applicationsGrpc=19417 \
  --set agent.ports.applicationsHttp=19418
```

2 つは独立して動きます。Master、ユーザー、キー、データは別々で、どちらもクラスター全体を見ます。2 つ目には[サイズ](#サイズ)に書いたリソースがもう 1 つ分必要で、受け取るのは自分のアドレス `http://atlhyper-otel-collector.atlhyper-two.svc:4317` に送られたテレメトリーだけです。外部の ClickHouse を使う場合は、`station.clickhouse.database` も別にする必要があります。

#### うまく動かないとき

まず Pod を見て、次に正常でない Pod のログを見ます。

```bash
kubectl -n atlhyper get pods -o wide
kubectl -n atlhyper describe pod <pod>                           # 起動しない理由
kubectl -n atlhyper logs atlhyper-station-0 -c station           # Kubernetes の読み取り、Master への報告
kubectl -n atlhyper logs atlhyper-station-0 -c collector         # テレメトリーの受信と保存
kubectl -n atlhyper logs atlhyper-station-0 -c clickhouse
kubectl -n atlhyper logs <agent-pod>                             # ノードのメトリクス、コンテナのログ
kubectl -n atlhyper logs deployment/atlhyper-controller
```

| 見えること | 確認するところ |
|------------|----------------|
| クラスター全体がオフラインと表示される | Station：`station` のログ。Pod がまったく起動しないときは、`describe` に理由が出ます（ボリュームを接続できないなど） |
| リソースは見えるが、トレース・ログ・メトリクスにデータソース（ClickHouse）に接続できないと表示される | Station の中の ClickHouse。Pod の状態が `Init:2/3` なら ClickHouse が起動中、`Init:CrashLoopBackOff` なら起動できていません。ボリュームがいっぱいになったときなどに起こります。[アップグレード](#アップグレード)の「ボリュームを大きくする」を見てください。`Running` で `2/3` のときは `collector` のログを見ます |
| Station の Pod が `Init:CrashLoopBackOff` のままで、`check-clickhouse-cpu` のログに AVX2 と出ている | そのノードの CPU が、指定した ClickHouse のイメージには古すぎます。公式イメージは 26.6 から AVX2 が必要ですが、2013 年より前のプロセッサーや小型機の多く（Celeron、Atom）にはありません。既定の 24.8 は AVX2 なしで動きます。AVX2 なしで動く最新の長期サポート版は 26.3 です：`--set station.clickhouse.image=docker.io/clickhouse/clickhouse-server:26.3`。それより新しい版には、こうしたマシン向けの公式イメージはなく、単体でダウンロードするプログラムだけがあります。その間も AtlHyper のほかの部分は動き続けます |
| あるアプリケーションのトレース・ログ・メトリクスがない | アプリケーションが送っている先のアドレス、次に Station の `collector` のログ |
| あるノードのメトリクスやコンテナのログがない | そのノードの Agent。`Pending` で、`describe` に「didn't have free ports」とある場合は、そのノードの別の Pod が同じポート（19133、19888）を使っています。`agent.ports` で別のポートにしてください（書き方は[もう 1 つインストールする](#同じクラスターにもう-1-つインストールする)を参照）。再起動を繰り返す場合はログを見ます |
| アプリケーションは送っているのに、何も届かない | アプリケーションのノードにある Agent のログ。`agent.applications.route=station` と Pod のアドレスのある行が出ていれば、Agent がクラスターのネットワークを見分けられていません。[上](#アプリからデータを送る)を参照。ログに何もなく、アプリケーションがタイムアウトする場合は、そのノードに Agent がないか、ネットワークポリシーに止められています |
| ノードのメトリクスはあるのに、Pod の使用量がない | Agent の `collector` のログで `kubeletstats` を含む行を見ます。kubelet がサービスアカウントのトークンを受け付け（デフォルト）、`agent.kubelet.port` で待ち受けている必要があります |
| しばらくデータがない、またはデータの新しさの表示に「失われた」と出る | ClickHouse が書き込めなかったか、Station が再起動しています。Station の `clickhouse` のログと、ボリュームの空きを確認します（[アップグレード](#アップグレード)を参照） |
| ボリュームの使用量が出ない | hostPath のボリュームはノードのディスク上のディレクトリで、自分のサイズがなく、Kubernetes は使用量を報告しません。自分で入れた local-path が作るボリュームも、既定ではこれです。代わりにそのノードのディスクを見てください。k3s 付属の local-path では数字が出ますが、そのボリュームだけでなくディスク全体の使用量です。AtlHyper はそのディスクの使用量として扱い、個別には表示しません |
| SLO のページが空 | 「環境チェック」に、認識した入口の種類と足りないものが表示されます。[入口のリクエスト](#入口のリクエスト)を参照してください |

**Station のノードが故障したとき。** Station には、同時に 1 つのノードでしか使えないボリュームがあります。ノードの電源やネットワークが切れると、Kubernetes には Station がまだそこで動いているかどうかが分からないため、別の場所では起動しません。ノードが戻るか、人が対処するまで、クラスターはオフラインと表示され、テレメトリーも受け取れません。

```bash
kubectl -n atlhyper get pod atlhyper-station-0 -o wide    # NODE が動いている場所。数分後からは Terminating のまま
kubectl get nodes                                         # そのノードは NotReady
```

ノードが戻れば、Station はそのまま続けて動きます。戻らない場合は、まずそのマシンの電源が本当に切れていることを確かめてください。ClickHouse がまだ動いていると、データが壊れるおそれがあります。そのうえで、ノードが使えないことを Kubernetes に伝えます。Kubernetes はそのノードの Pod を取り除いてボリュームを解放し、Station は別のノードで起動します。

```bash
kubectl taint nodes <node> node.kubernetes.io/out-of-service=nodeshutdown:NoExecute
kubectl taint nodes <node> node.kubernetes.io/out-of-service-                          # あとで、ノードが直ったら
```

これには、ほかのノードからも届くストレージが必要です。ボリュームが故障したノード自身のディスクにある場合は移せません。ノードを直すか、ボリューム要求（PVC）`atlhyper-station-data` を削除してアップグレードのコマンドをもう一度実行し、空から始めてください。

#### アンインストール

```bash
helm uninstall atlhyper --namespace atlhyper
```

データベース、テレメトリーデータ、キーは残ります。同じ名前で再インストールすると続きから使えます。これらも（v3 のボリュームが残っていればそれも）削除するには：

```bash
kubectl -n atlhyper delete pvc,secret -l app.kubernetes.io/instance=atlhyper
```

コンテナのログを集めていた場合、各ノードに小さなディレクトリ `/var/lib/atlhyper-agent` が残ります。ノード上で削除してください。クラスターにもう 1 つインストールしてある場合は、こちらの分 `/var/lib/atlhyper-agent/<Namespace>_<リリース名>` だけを削除します。

### ソースから実行する場合の前提条件

- Go 1.26（`go.mod` を参照）
- Node.js 24
- Station を動かす Kubernetes クラスター
- 任意：ClickHouse に書き込む OpenTelemetry Collector。ない場合、Station は Kubernetes のみのモードで動きます（リソース、イベント、変更、操作は使えますが、トレース・ログ・メトリクス・SLO のページにはテレメトリー未導入と表示されます）。

### クイックスタート（開発）

コマンドはすべてリポジトリのルートで実行します。

**1. Master を起動**
```bash
export MASTER_ADMIN_USERNAME=admin
export MASTER_ADMIN_PASSWORD=$(openssl rand -base64 16)
export MASTER_JWT_SECRET=$(openssl rand -base64 32)
export MASTER_ENCRYPTION_KEY=$(openssl rand -base64 48)

go run ./cmd/atlhyper_master_v2
# API: :8080, Station エンドポイント: :8081
# SQLite ファイル: data/master.db
```

**2. Web 画面を起動**します。コードの変更はすぐに反映されます。`/api` はこのマシンの Master（ポート 8080、または `MASTER_GATEWAY_PORT`）に転送されます。
```bash
cd atlhyper_web
npm ci --legacy-peer-deps
npm run dev
# http://localhost:3000 を開く
```

**3. クラスターを登録して Station を起動**

管理者でログインし、**設定 → クラスター** でクラスター ID を登録してトークンを発行します（トークンは一度だけ表示されます）。トークンがないと Station は起動しません。
```bash
export AGENT_MASTER_URL=http://localhost:8081
export AGENT_MASTER_TOKEN=<issued-token>
export AGENT_CLUSTER_ID=my-cluster          # 登録したクラスター ID と一致させる
export AGENT_KUBECONFIG=$HOME/.kube/config  # クラスター内で動かす場合は不要
# 任意: export AGENT_CLICKHOUSE_ENDPOINT=clickhouse://localhost:9000

go run ./cmd/atlhyper_station
```

### Web UI を組み込んだ Master

イメージに入っているのはこれです。`-tags webui` を付けないと Master に Web UI はなく、ブラウザーにその旨が表示されます。API はそのまま使えます。

```bash
(cd atlhyper_web && npm ci --legacy-peer-deps && npm run build)
go build -tags webui -o atlhyper-controller ./cmd/atlhyper_master_v2
```

### Web のテスト

```bash
cd atlhyper_web
npm test                                       # 単体テスト
npm run test:e2e:browser                       # 初回のみ：ヘッドレスブラウザを取得
npm run test:e2e                               # Web UI を組み込んだ Master をビルドし、全ページを開いて確認。API は偽物
```

### コンテナイメージ

Dockerfile は `deploy/docker/` にあります。リポジトリのルートでビルドします。

```bash
docker build -f deploy/docker/Dockerfile.controller -t atlhyper-controller .   # Master（Web UI を含む）
docker build -f deploy/docker/Dockerfile.station    -t atlhyper-station .
```

Agent に専用のイメージはなく、Station のイメージに入っているもう 1 つのプログラム（`atlhyper-agent`）です。アップグレードでは、この 1 つのイメージで両方が入れ替わります。Station の Collector もこのイメージに入っていて（`atlhyper-station collect`）、専用のコンテナで動きます。メモリーを使うのは Collector で、止まっても Station は報告を続けます。公式の OpenTelemetry Collector のライブラリから作られ、作るテーブルは公式のものと同じです。

Master のデータベースは 1 つの SQLite ファイルなので、同時に動かせるレプリカは 1 つだけです。Master イメージではデータベースの既定は `/app/data/master.db` です。`/app/data` に永続ボリュームをマウントしてください。マウントしないとコンテナを入れ替えたときにデータが残りません（起動ログに出ます）。

Master はユーザー 10001（グループ 10001）で動作し、このボリュームに書き込める必要があります。以前のイメージは root で動作していたため、そのとき書き込まれたボリュームは root の所有です。Kubernetes では Pod の `securityContext` に `fsGroup: 10001` を設定します。`fsGroup` を無視するストレージ（hostPath など）と Docker のバインドマウントでは、Master を止めてから、データのあるマシンで `chown -R 10001:10001 <ディレクトリ>` を実行します。データベースに書き込めない場合 Master は起動せず、どのファイルか、所有者は誰か、どうすればよいかをエラーに出します。Helm チャートは `fsGroup` を自分で設定します。

### 設定リファレンス

ここに載せていない既定値（各種の上限、保持期間、タイムアウト）は `atlhyper_master_v2/config/types.go` と `atlhyper_agent_v2/config/types.go` にあります。

#### Master

| 変数 | 必須 | デフォルト | 説明 |
|------|------|------------|------|
| `MASTER_ADMIN_USERNAME` | はい | - | 最初の管理者のユーザー名。起動時に、ログインできる管理者がまだいないときだけ作成します。英小文字・数字・`. _ -` の 3〜32 文字で、先頭は英字か数字。満たさないとその起動に失敗します |
| `MASTER_ADMIN_PASSWORD` | はい | - | その管理者のパスワード。アカウントを作るときにだけ使います。12 文字以上で、よくあるパスワードは使えません。満たさないとその起動に失敗します。管理者がいる間はどちらも使わないので、最初の管理者を削除しても、次の起動で戻ることはありません。[メンバーとパスワード](#メンバーとパスワード)を参照 |
| `MASTER_JWT_SECRET` | はい | - | Web セッションの署名鍵。32 バイト以上 |
| `MASTER_ENCRYPTION_KEY` | はい | - | 保存する認証情報（モデルの API キー、通知設定）を暗号化する鍵。32 バイト以上。データベースにはこの鍵で暗号化した検証値が保存され、鍵がデータベースと一致しないと起動に失敗します。データベースをバックアップするときは鍵も別に保管してください |
| `MASTER_ENCRYPTION_PREVIOUS_KEYS` | いいえ | - | カンマ区切りの古い鍵。`MASTER_ENCRYPTION_KEY` のローテーション中に復号だけに使い、起動時に現在の鍵で暗号化し直します。切り替えたあとも 1 日は残してください。外すと、それまでに渡したパスワード設定用の URL が使えなくなります |
| `MASTER_ENCRYPTION_DISCARD_UNDECRYPTABLE` | いいえ | - | 暗号化の鍵をなくしたときだけ使い、普段は設定しません。[暗号化の鍵をなくしたとき](#暗号化の鍵をなくしたとき)を参照 |
| `MASTER_GATEWAY_PORT` | いいえ | `8080` | Web/API のポート |
| `MASTER_AGENTSDK_PORT` | いいえ | `8081` | Station が接続するポート |
| `MASTER_DB_PATH` | いいえ | `data/master.db` | SQLite ファイル。作業ディレクトリからの相対パス（イメージでは `/app/data/master.db`）。再発ジャーナル `incident-journal.db` も同じディレクトリに置かれます |
| `MASTER_PUBLIC_URL` | いいえ | - | ユーザーが AtlHyper を開くアドレス（例 `https://atlhyper.example.com`）。通知にインシデントへのリンクを付ける、メンバーへのメールにどの AtlHyper かを書くほか、[外部アカウントでのログイン](#外部アカウントでのログイン)のリダイレクト URI、[MCP エンドポイント](#claude-の接続mcp)のアドレス、[クラスター外のマシン](#クラスター外のマシン)に表示するコマンドに使います |
| `MASTER_TIMEZONE` | いいえ | `UTC` | 通知で時刻を表示する IANA タイムゾーン。保存と API は常に UTC |
| `MASTER_GATEWAY_CLIENT_IP_HEADER` | いいえ | - | 最も外側の入口（CDN など）が実際のクライアントアドレスを書くヘッダー名。空のときは TCP の接続元アドレスを使います。`X-Forwarded-For` はクライアントが偽装できるので使わないでください。設定しないと、間違いが続いたときのロックはアカウントだけになってアドレスにはかからず、下のアドレスごとのリクエスト制限は、同じプロキシを通る全員で共有されます |
| `MASTER_GATEWAY_RATE_LIMIT_PER_MINUTE`、`MASTER_GATEWAY_LOGIN_RATE_LIMIT_PER_MINUTE`、`MASTER_GATEWAY_MAX_BODY_KB` | いいえ | `3000`、`20`、設定を参照 | Web API のリクエスト制限。最初の 2 つはクライアントのアドレスごとに数え、IPv6 は /64 を 1 つのアドレスとして数えます。ログインの制限を超えると、パスワードが正しくてもその 1 分が過ぎるまでログインできません。`MASTER_GATEWAY_CLIENT_IP_HEADER` を設定しないと、同じプロキシの後ろにいる全員でこの数を共有します（ログインは全員合わせて 1 分に 20 回） |
| `MASTER_SESSION_ACCESS_TTL`、`MASTER_SESSION_IDLE_TIMEOUT`、`MASTER_SESSION_MAX_LIFETIME` | いいえ | 設定を参照 | Web セッションの有効期間。画面は `HttpOnly` Cookie のリフレッシュトークンでアクセストークンをバックグラウンドで更新します。ログアウトやアカウントの停止で、そのセッションはすぐに終わります |
| `MASTER_OIDC_ISSUER` | いいえ | - | OpenID Connect プロバイダーでのログインを有効にします。[外部アカウントでのログイン](#外部アカウントでのログイン)を参照してください。設定すると `MASTER_OIDC_CLIENT_ID`、`MASTER_OIDC_CLIENT_SECRET`、`MASTER_OIDC_COOKIE_SECRET`（32 バイト以上）、`MASTER_PUBLIC_URL` が必須になります |
| `MASTER_OIDC_PROVIDER_ID` | いいえ | `sso` | プロバイダーの名前。リダイレクト URI に入り、外部アカウントの名前の後ろにも付きます。小文字の英字、数字、`-`、`_` |
| `MASTER_OIDC_DISPLAY_NAME` | いいえ | `SSO` | ログインボタンに表示する名前 |
| `MASTER_OIDC_IDENTITY_KEY` | いいえ | issuer と同じ | 外部アカウントをどの発行者のものとして保存するか。プロバイダーの issuer が変わったときだけ使います |
| `MASTER_OIDC_PROVIDERS` | いいえ | - | 複数のプロバイダーを使うときの名前（カンマ区切り）。それぞれに `MASTER_OIDC_<名前>_ISSUER`、`_CLIENT_ID`、`_CLIENT_SECRET`（この 3 つは必須）、`_DISPLAY_NAME`、`_IDENTITY_KEY`、`_TRUSTED_DOMAINS`、`_REAUTH_DAYS` があります。上の、1 つだけのときの変数とは一緒に使えません |
| `MASTER_SMTP_HOST`、`MASTER_SMTP_PORT`、`MASTER_SMTP_USERNAME`、`MASTER_SMTP_PASSWORD`、`MASTER_SMTP_FROM` | いいえ | - | 確認コードと通知を送るメールサーバー。**設定 → 通知** の送信設定の代わりに使います。[メンバーとパスワード](#メンバーとパスワード)を参照してください。5 つすべてを指定するか、どれも指定しません。足りないもの、空のもの、正しくないものがあると、Master は起動せず、どれかを示します。暗号化した接続でだけ送ります。ポート `587` は STARTTLS、それ以外は接続の最初から TLS です |
| `MASTER_AGENT_AUTH_MODE` | いいえ | `enforce` | Station が送るトークンの検証：`off` / `warn` / `enforce`。それ以外の値では起動に失敗します |
| `MASTER_BOOTSTRAP_CLUSTER_ID`、`MASTER_BOOTSTRAP_AGENT_TOKEN` | いいえ | - | 初回起動時にクラスターを 1 つ登録します。先にサインインしてトークンを発行しなくても Station が接続できます（Helm チャートが使用）。両方を指定するか、どちらも指定しません。トークンは `atlk_` の後に英数字、`-`、`_` が 43 文字以上続く形式です。クラスターが一度登録された後は無視されます |
| `MASTER_AGENTSDK_MAX_SNAPSHOT_MB` | いいえ | 設定を参照 | スナップショット 1 件の最大サイズ |
| `MASTER_MCP_ENABLED` | いいえ | `false` | MCP エンドポイント（Streamable HTTP、読み取り専用ツール）を `<MASTER_PUBLIC_URL>/mcp` で有効にします。Web UI と同じポートです。[Claude の接続](#claude-の接続mcp)を参照してください。有効にすると `MASTER_PUBLIC_URL` が必須になり、`https` のアドレスでなければなりません（`http` は localhost のみ） |
| `MASTER_MCP_TRUSTED_PROGRAMS` | いいえ | - | Claude のほかに接続を認めるプログラム。プログラムのクライアント メタデータ ドキュメントの `https` アドレスの先頭部分を、カンマ区切りで指定します（例 `https://client.example.com/oauth/`） |
| `MASTER_MCP_RATE_LIMIT_PER_MINUTE`、`MASTER_MCP_MAX_RESULT_CHARS` | いいえ | 設定を参照 | MCP エンドポイントの制限 |
| `MASTER_AI_SEED_PROVIDER`、`MASTER_AI_SEED_NAME`、`MASTER_AI_SEED_MODEL`、`MASTER_AI_SEED_API_KEY`、`MASTER_AI_SEED_BASE_URL` | いいえ | - | 初回起動時、プロバイダーがまだなければ 1 つ作成します（`gemini` / `openai` / `anthropic` / `ollama`）。用途の割り当ては **設定 → AI** で行います |
| `MASTER_AI_MAX_AUTO_INVESTIGATIONS` | いいえ | `3` | 自動の詳細調査を同時に実行する上限。超えた分は順番待ちになります。人が始めた調査は待たず、件数にも含めません |
| `MASTER_AI_BEDROCK_REGION` | いいえ | 設定を参照 | Bedrock プロバイダーが使う AWS リージョン |
| `MASTER_AI_GITHUB_PRIVATE_REPOS` | いいえ | - | AI の GitHub ツールが読めるプライベートリポジトリ（`owner/repo`、カンマ区切り）。空なら公開リポジトリのみ。認証情報を置いているリポジトリは入れないでください |
| `GITHUB_APP_ID`、`GITHUB_APP_SLUG`、`GITHUB_PRIVATE_KEY_PATH`、`GITHUB_CALLBACK_URL` | いいえ | 設定を参照 | GitHub 接続に使う GitHub App。コールバックは `<Web のアドレス>/auth/github/callback` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | いいえ | - | AtlHyper 自身のトレース、ランタイムメトリクスとログを送る OTLP エンドポイント。未設定のときは、AtlHyper 自身は AI アプリにもサービスのランタイムタブにも出ません |
| `MASTER_PPROF_PORT` | いいえ | `0` | `/debug/pprof/` だけを提供するポート。Station が Master をプロファイルできるようにします。`0` で無効 |
| `MASTER_LOG_LEVEL`、`MASTER_LOG_FORMAT` | いいえ | `info`、`text` | ログレベルと形式（`text` / `json`） |

#### Station

| 変数 | 必須 | デフォルト | 説明 |
|------|------|------------|------|
| `AGENT_MASTER_URL` | いいえ | `http://localhost:8081` | Master のアドレス。ポートは Station 用のもの（`MASTER_AGENTSDK_PORT`） |
| `AGENT_MASTER_TOKEN` | はい | - | **設定 → クラスター** で発行したクラスタートークン。すべてのリクエストで `Authorization: Bearer` として送ります。認証情報として扱ってください |
| `AGENT_CLUSTER_ID` | いいえ | kube-system の UID | クラスター ID。登録したものと一致させます |
| `AGENT_KUBECONFIG` | いいえ | - | kubeconfig のパス。空なら `KUBECONFIG`、それも空ならクラスター内の設定を使います |
| `AGENT_CLICKHOUSE_ENDPOINT` | いいえ | - | ClickHouse のアドレス（例 `clickhouse://localhost:9000`）。空なら Kubernetes のみのモード |
| `AGENT_CLICKHOUSE_DATABASE` | いいえ | `atlhyper` | ClickHouse のデータベース |
| `AGENT_CLICKHOUSE_QUERY_MEMORY_MIB` | いいえ | `4096` | 1 つのクエリが ClickHouse で使えるメモリの上限（最大 4096）。Helm チャートは ClickHouse のメモリ上限の半分を設定します |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | いいえ | - | Station が外形監視の結果を送る先。未設定でもプローブは動きますが、SLO に外からの視点のデータが出ません |
| `AGENT_PROBE_INTERVAL`、`AGENT_PROBE_TIMEOUT`、`AGENT_PROBE_CONFIG_INTERVAL` | いいえ | 設定を参照 | 外形監視のタイミング。ドメインごとの間隔は Web 画面で設定します |
| `AGENT_HEALTH_ADDR` | いいえ | `:8082` | ヘルスチェックのアドレス |
| `AGENT_LOG_LEVEL`、`AGENT_LOG_FORMAT` | いいえ | `info`、`text` | ログレベルと形式 |

### メンバーとパスワード

**入れる人は 1 つの一覧で決まります。** **設定 → メンバー** には 1 人 1 行で、メールアドレスとレベルがあります。一覧にない人は、どの方法でも入れません。追加するときはメールアドレスを入力し（一度に何件でも可）、レベル 1〜3 を選びます。AtlHyper から本人には知らせないので、自分で伝えてください。本人は初回に、そのメールアドレスの[外部アカウント](#外部アカウントでのログイン)でログインするか、パスワードを設定します。それ以降、そのメールアドレスで使えるログイン方法はその 1 つだけです。

**パスワードは本人が設定します。** はじめてのときも、忘れたときも同じです。ログイン画面の **はじめての方、パスワードを忘れた方** から、メールアドレスに 6 桁の確認コードが届きます。10 分以内に 1 回だけ使え、コードと新しいパスワードを入力するとそのままログインします。そのメールアドレスが一覧にあってもなくても、画面の表示は同じです。パスワードは 12 文字以上で、よくあるものは使えません。新しいパスワードを設定すると、それまでのログインはすべて終了し、つながっている外部プログラムも切断されます。**マイアカウント** での変更にも、自分のメールアドレスに届くコードを使います。変更すると、使っているブラウザーでもログインし直します。管理者がほかの人のパスワードを見たり、設定したり、変更したりすることはできません。

**コードを送るにはメールサーバーが必要です。** **設定 → 通知** の送信設定を、通知メールと共用します。最近のメールが送れたかどうかも同じ画面で確認できます。変更できるのは管理者だけで、変更の前に本人かどうかをもう一度確認します。ここを変えられる人は、ほかの人あてのコードを受け取れるためです。1 時間に送るのは、種類ごとに 60 通までです。まだ登録していない人にコードが届かないときや、コードが何度も通らないときは、管理者が **設定 → メンバー** のその人の行の「⋯」から、最初のパスワードを設定する URL を発行して渡せます。送信設定がない間はこの方法だけで、ログイン画面にコードの入口は出ません。URL は一度だけ表示され、24 時間以内に 1 回だけ使えます。URL を持つ人は誰でもその人としてログインできるため、表示する前に管理者本人かどうかをもう一度確認します。メール送信を設定していない場合、**マイアカウント** での変更には今のパスワードを使います。忘れたときは、管理者が **登録をやり直してもらう** を選び、同じように URL を渡します。管理者自身が忘れた場合に使えるのは、下のコマンドだけです。メールアドレスのないアカウント（最初の管理者など）は、いつもこの方法になります。**マイアカウント** で自分で追加するか、管理者以外なら管理者に登録してもらえます。

**メールサーバーはデプロイ時の設定でも指定できます。** アカウントをほかの秘密情報と一緒に管理できます。Helm チャートでは、ユーザー名とパスワードを自分の Secret に入れ、残りを values に書きます。

```bash
kubectl -n atlhyper create secret generic atlhyper-smtp \
  --from-literal=username='<ユーザー名>' --from-literal=password='<パスワード>'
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

このときは **設定 → 通知** の送信設定ではなく、こちらを使います。その画面ではサーバー、ポート、送信元アドレス、最近のメールを確認できますが、ユーザー名は表示されず、誰も変更できません。以前そこに入力した設定は残っていて、変数をなくすとまた使われます。`MASTER_SMTP_FROM` には、このアカウントで送信できるアドレスを指定してください。Master は起動時にだけ読み込むので、Secret を変えたら再起動してください。

**メールアドレスが変わった人がいるとき。** メールアドレスは一覧の一部なので、本人ではなく管理者が一覧で変更します。変更すると、その人のログインはすべて終了し、以前のパスワードや外部アカウントは使えなくなります。新しいメールアドレスで登録し直せば、アカウント、レベル、記録はそのままです。以前のメールアドレスにはメールで知らせます。管理者のメールアドレスはほかの人が変更できません。先に降格してください。

**管理者は必ず 1 人残ります。** ログインできる最後の管理者は、削除・無効化・降格ができません。まだ登録していない管理者は数えません。外部アカウントで今は入れない管理者（そちら側でメールアドレスが変わった、またはそのプロバイダーが設定から外された）も数えず、誰かは **設定 → メンバー** でわかります。外部アカウントの管理者しか残っていないときは **設定 → メンバー** に表示されます。プロバイダーが使えなくなったときのために、パスワードを設定した管理者をもう 1 人残しておいてください。

**ほかの端末のログインを終了する。** **マイアカウント** のボタンで、このブラウザー以外のログインをすべて終了し、つながっている外部プログラムも切断します。外部アカウントの人も使えます。

**コードが届かないとき、管理者が誰も入れないとき。** この名前空間で `kubectl exec` を実行できる人は、次のコマンドでパスワードを設定する URL を得られます。マスターが動いている間に実行でき、アカウント名でもメールアドレスでも指定できます。どちらもないアカウントは、**設定 → メンバー** に出る番号（`'#12'` など）で指定します。

```bash
kubectl -n atlhyper exec deployment/atlhyper-controller -- ./atlhyper-controller reset-password admin
```

古いパスワードはすぐに使えなくなり、そのアカウントのログインはすべて終了します。唯一の管理者が外部アカウントを使っていて、それでログインできなくなったときは、`--switch-to-password` を付けます。そのアカウントはパスワードでのログインに変わり、外部アカウントは使えなくなります。`MASTER_ADMIN_PASSWORD` を変えても効果はありません。アカウントを作るときにだけ使う値です。

**間違いが続いてロックされたとき。** パスワードを続けて何度か間違えると、そのアカウントはしばらくロックされます（最長で約 1 時間）。ログイン中の人には影響せず、以前そのアカウントでログインしたブラウザーからは引き続きログインできます。管理者は **設定 → メンバー** でロックを解除できます。同じアドレスからの間違いが多いときは、そのアドレスもロックします。ただし、マスターが実際のアドレスを知っている場合に限ります。手前にプロキシや CDN があるときは `MASTER_GATEWAY_CLIENT_IP_HEADER` を設定してください。

### 外部アカウントでのログイン

メンバーは、パスワードを設定する代わりに、Google や、ほかの OpenID Connect プロバイダーでもログインできます。ここでは Google を例にします。

**1. プロバイダーに AtlHyper を登録します。** Google Cloud コンソールで **Google Auth Platform → クライアント**を開き、種類が**ウェブ アプリケーション**のクライアントを作成して、承認済みのリダイレクト URI を 1 つ入力します。

```text
https://atlhyper.example.com/api/v2/auth/federation/google/callback
```

これは `<MASTER_PUBLIC_URL>/api/v2/auth/federation/<MASTER_OIDC_PROVIDER_ID>/callback` で、1 文字も違ってはいけません。Master は起動時にこの URI をログに書きます。クライアント ID とクライアント シークレットを控えてください。

**2. Master を設定します。** Helm チャートの場合、2 つの秘密の値は自分の Secret に入れ、残りは values に書きます。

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

issuer は、プロバイダーのディスカバリー文書にあるものと完全に同じにします。末尾にスラッシュがあれば、それも含めます。ほかのプロバイダーも、issuer を置き換えるだけで同じように使えます。プロバイダー ID はリダイレクト URI に入るので、短くしてください。

**ログインできる人。** [メンバー一覧](#メンバーとパスワード)にある人だけです。プロバイダーから届くメールアドレスが一覧にあり、プロバイダーが確認済みとしている必要があります。初回のログインからすぐに入れ、レベルは一覧のとおりです。一覧にない人には、その旨が表示されます。メールアドレスを追加してから、もう一度ログインしてもらってください。そのメールアドレスが以前にパスワードや別のプロバイダーで登録されているときは、どれを使うかが表示されます。

**メールアドレスはログインのたびに確認します。** プロバイダー側でメールアドレスが変わっていると、その人のログインはすべて終了し、外部プログラムも切断されます。新しいメールアドレスも一覧に追加すると、次のログインで元のアカウントに戻ります。レベルは新しい行のものになります。

**名前。** 外部アカウントの名前は本人がプロバイダーで自由に付けたものなので、監査ログと各画面では必ず `Alice (google)` のようにプロバイダーの名前が付きます。

**外部アカウントが他人に使われている疑いがあるとき**は、**設定 → メンバー** のその人の行で **ログインを終了** を押します。その人のログインがすべて終了し、外部プログラムも切断されます。本人は再びログインできるので、先にプロバイダー側でパスワードを変えてもらうか、アカウントを無効にしてください。

**プロバイダーに接続できないとき**に影響を受けるのは、この方法でのログインだけです。ボタンにそう表示され、復旧すると自動でまた使えるようになります。

**プロバイダーの issuer が変わり**、ユーザーはそのままの場合は、`MASTER_OIDC_IDENTITY_KEY` に元の issuer を設定すると、これまでのアカウントがそのまま認識されます。それ以外では設定せず、設定したあとは変更しないでください。

**複数のプロバイダーを使うとき。** 名前を `MASTER_OIDC_PROVIDERS` に並べ、プロバイダーごとに `MASTER_OIDC_<名前>_…` の変数を用意します。`<名前>` は大文字にし、`-` は `_` に置き換えます。`MASTER_OIDC_COOKIE_SECRET` は全体で 1 つのままです。クライアント シークレット（`MASTER_OIDC_GOOGLE_CLIENT_SECRET` など）はこれまでどおり自分の Secret から渡します。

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

プロバイダーごとにボタンとリダイレクト URI（上の URI の `google` をその名前に置き換えたもの）があり、1 つに接続できなくてもほかには影響しません。1 つのメールアドレスで使えるプロバイダーは 1 つだけです。あるプロバイダーで登録した人は、同じメールアドレスの別のプロバイダーではログインできません。1 つだけのときの書き方からはいつでも切り替えられます。名前と issuer が同じなら、アカウントはそのままです。2 つの書き方は混ぜられません。一覧に入れ忘れたプロバイダーがあるなど、書き方に誤りがあると Master は起動せず、エラーに変数名が表示されます。プロバイダーの名前を変えたとき、一覧から外したときは、それでログインしていた人は全員ログインし直す必要があります。

**特定のドメインのメールアドレスを信頼する。** 会社の認証システムには、メールアドレスが確認済みかどうかを伝えないものがあります。`MASTER_OIDC_<名前>_TRUSTED_DOMAINS` にドメイン（サブドメインは含みません）を書くと、このプロバイダーから来たそのドメインのアドレスを確認済みとして扱います。プロバイダーの管理者がアドレスを発行しているドメインだけを書いてください。「未確認」と伝えられたアドレスも認めます。AtlHyper には、何も伝えられない場合と区別できないためです。空のときは、プロバイダーが確認済みと伝えたアドレスだけを認めます。

**数日ごとにプロバイダーで確認する。** 会社がある人のアカウントを停止しても、AtlHyper には伝わりません。`MASTER_OIDC_<名前>_REAUTH_DAYS` を `7` にすると、このプロバイダーでログインした人は 7 日ごとにログインし直し、そのあと元のページに戻ります。プロバイダー側で停止された人は入れなくなります。その人が接続した外部プログラムも、遅くとも 1 時間後には止まります。すでに切断されたプログラムは、もう一度接続する必要があります。既定の `0` では何も求めません。日数を減らすと、すでにあるログインにも新しい日数が適用されます。

**Microsoft 365（Entra ID）。** 標準の OpenID Connect プロバイダーとして使えますが、実際のテナントではまだ確認していません。次の 4 点に注意してください。

- issuer には、上のように自分のテナントの ID を書きます。`common` と `organizations` は使えません。
- Microsoft はメールアドレスが確認済みかどうかを伝えないため、会社のドメインを `MASTER_OIDC_MICROSOFT_TRUSTED_DOMAINS` に書きます。ほかのドメインのアドレスを持つゲストは信頼されません。
- アプリの登録は変えないでください。同じ人でも登録ごとに ID が異なるため、別の登録にすると全員が新しい人として扱われます。クライアント シークレットの期限が切れたら、同じ登録で新しくしてください。
- `MASTER_OIDC_MICROSOFT_REAUTH_DAYS` は `7` をおすすめします。退職した人は、遅くとも 1 週間で入れなくなります。

### Claude の接続（MCP）

MCP エンドポイントを使うと、Claude が AtlHyper を直接調べられます。見るだけで、変更はできません。既定では無効です。有効にするには、利用者が開くアドレスと変数を 1 つ設定します。

```yaml
master:
  publicURL: https://atlhyper.example.com
  extraEnv:
    - { name: MASTER_MCP_ENABLED, value: "true" }
```

アドレスは `https://atlhyper.example.com/mcp` で、Web UI と同じポート、同じホスト名です。Master の手前にあるものは、`/mcp`、`/oauth/`、`/.well-known/` を含め、ホスト名全体を転送する必要があります。チャートの Ingress と HTTPRoute はそうなっています。Web 版・デスクトップ版・モバイル版の Claude は Anthropic のサーバーから接続するため、このアドレスはインターネットから HTTPS で届かなければなりません。Claude Code は手元のパソコンから接続します。

**つなぎ方。** **マイアカウント**（自分の名前のメニュー）にアドレスと手順があります。

- Web 版・デスクトップ版・モバイル版の Claude：**Settings → Connectors → Add custom connector** でアドレスを入れ、**Connect** を押します。
- Claude Code：`claude mcp add --transport http atlhyper https://atlhyper.example.com/mcp` を実行し、Claude Code で `/mcp` と入力します。

続いて AtlHyper にログインします（ローカルでも外部アカウントでも可）。どのプログラムか、どのアカウントを使うか、何が見えるかを示すページが出ます。確認は接続のたびに出ます。たった今、自分で始めた接続だけを許可してください。ほかの人から送られたこの種の URL を許可すると、その人のプログラムがあなたのアカウントにつながります。

**見られるもの**は、その人のその時点のレベルで決まり、呼び出しのたびに確認します。プログラムは何も変更できず、Secret と ConfigMap の内容も見られません。

**切断**は**マイアカウント**で行い、次の呼び出しから拒否されます。新しいパスワードを設定したとき、管理者がメールアドレスを変更したとき、ほかの端末のログインを終了したとき、管理者がログインを終了させたとき、アカウントを無効にしたか削除したときは、その人のプログラムをすべて切断します。1 つのブラウザーでログアウトしただけでは切断しません。接続は最長 90 日で、30 日使わなくても切れます。

**ほかのプログラム**は、クライアント メタデータ ドキュメント（`https` のアドレス）で自分を示し、そのアドレスが `MASTER_MCP_TRUSTED_PROGRAMS` のいずれかで始まっていれば接続できます。

**人がログインしないもの**（チャットボットなど）はサービスアカウントを使います。**設定 → メンバー**で作り、リクエストに `Authorization: Bearer <トークン>` を付けます。

### 暗号化の鍵をなくしたとき

`MASTER_ENCRYPTION_KEY` がデータベースと一致しないとき、マスターは起動を拒み、エラーに理由を書きます。まず鍵が本当に見つからないか確かめてください。ローテーション中なら元の鍵を `MASTER_ENCRYPTION_PREVIOUS_KEYS` に入れ、バックアップから戻したならそのバックアップを取ったときの鍵を使います。

どうしても見つからないときは、同じエラーにこの不一致のフィンガープリントが出ています。`MASTER_ENCRYPTION_DISCARD_UNDECRYPTABLE=<フィンガープリント>` を設定して起動し直すと、マスターは次のことをします。

- 設定したどの鍵でも復号できない認証情報を空にします：モデルの API キー、送信メールの設定、通知の受信者の設定（受信者の名前、種類、オンオフは残します）。設定画面で入れ直してください。
- 検証値を現在の鍵で暗号化し直し、ストアごとに空にした件数を起動ログに書きます（中身は書きません）。

設定した鍵でまだ復号できる認証情報は残り、ほかのデータ（ユーザーとそのパスワード、インシデント、監査、ほかの設定）には触れません。ただし、それまでに渡したパスワード設定用の URL は使えなくなります。フィンガープリントはその一回の不一致にだけ有効です。マスターが起動したら変数を外してください。残しておいても何もせず（マスターがログで知らせます）、あとで別の不一致が起きてもフィンガープリントが違うので、誤って空にすることはありません。変数を設定しないか値が違うときは、これまでどおり不一致なら起動せず、何も変えません。

---

## プロジェクト構造

```
atlhyper/
├── atlhyper_master_v2/     # Master
│   ├── gateway/            #   HTTP API、ログイン、権限表
│   ├── service/            #   ゲートウェイが使うクエリと操作の入口
│   ├── agentsdk/           #   Station エンドポイント（スナップショット、コマンド、ハートビート）
│   ├── processor/          #   スナップショットの処理
│   ├── datahub/            #   最新スナップショットのメモリ上の保存先
│   ├── mq/                 #   コマンドキュー
│   ├── database/           #   SQLite の保存とマイグレーション
│   ├── aiops/              #   AIOps エンジン（依存グラフ、ベースライン、リスク、状態機械、インシデント）
│   ├── ai/                 #   モデルのアダプター、ツール、調査、対話
│   ├── actions/            #   変更プラン（承認、実行、監視、元に戻す）
│   ├── notifier/           #   通知パイプラインとチャネル
│   ├── mcpserver/          #   MCP エンドポイント
│   ├── auth/               #   セッション、外部ログイン、トークン
│   └── ...                 #   機能ごとに 1 ディレクトリ：changes、errorgroups、capacity、
│                           #   probes、slo、postmortem、profiles、genai、insight、github など
│
├── atlhyper_station/       # Station：その Collector と、各 Agent の Collector の設定
├── atlhyper_agent_v2/      # Station：Kubernetes を読み、クエリとコマンドを実行するプログラム
│   ├── sdk/                #   Kubernetes と ClickHouse のクライアント
│   ├── repository/         #   Kubernetes リソースと ClickHouse クエリ
│   ├── service/            #   スナップショット、コマンド、外形監視
│   ├── concentrator/       #   時系列の集約
│   ├── scheduler/          #   スナップショット・コマンド・ハートビートのループ
│   └── gateway/            #   Master との通信
│
├── atlhyper_web/           # Web 画面（Next.js）
│   └── src/
│       ├── app/            #   ページ
│       ├── ui/             #   画面の領域ごとのコンポーネント
│       ├── queries/        #   データ取得
│       ├── api/            #   API クライアント
│       └── i18n/           #   中国語、日本語、英語
│
├── api/                    # OpenAPI 仕様（openapi.yaml）。フロントエンドの型はここから生成
├── model_v3/               # Master と Station が共有するデータモデル
├── common/                 # 共通パッケージ（logger、crypto、gzip など）
├── cmd/                    # エントリーポイント
├── deploy/docker/          # Dockerfile
├── deploy/helm/            # Helm チャートとそのテスト
├── tools/                  # 開発用ツール
└── docs/                   # スクリーンショットと翻訳
```

---

## AIOps エンジン

エンジンはスナップショットが届くたびに動きます。設計の原則は、どのスコアも説明できることです。リスクの値はどれも、それを生んだ入力とルールまでたどれます。ブラックボックスのモデルは使いません。

### 依存グラフ

スナップショットごとに構築します。

```
Ingress / entry ──routes_to──▶ Service ──selects──▶ Pod ──runs_on──▶ Node
                                 │
                                 └──calls──▶ Service (from traces)
```

トレースやログにだけ現れるサービスもグラフに入ります。Job と CronJob も、失敗を記録する場所としてグラフに入ります。

### ベースラインとシグナル

- **統計型** — 対象ごとのメトリクス（ノードの使用率と圧迫、Pod の再起動と準備状態、トレースから得るサービスのリクエスト数・エラー率・レイテンシ、入口のエラー率とレイテンシ、ログの件数）を、対象ごとに学習した指数移動平均とそのばらつきと比べます。
- **普段より悪いまま** — サービスのエラー率、P95 レイテンシ、エラーログ、リクエスト数を、過去 7 日の同じ時刻と、悪化する前の数時間と比べます。エンドポイントごとにも自身の普段の P95 と比べるので、リクエストの数 % しかないエンドポイントの遅延も、サービス全体が正常に見えるときに見つかります。
- **確定的** — はっきりした障害にはベースラインは要りません：OOMKilled、CrashLoopBackOff、イメージ取得や設定のエラー、コンテナのクラッシュの繰り返し、Deployment が利用できない、Job の失敗、重要な Kubernetes イベント、エラーログの急増。

### リスクスコア

3 段階で求めます。対象自身のシグナルからローカルなリスクを出し、新しい問題ほど重く見るための時間の重みを掛け、依存グラフに沿って伝播させて、依存先の状態を対象のリスクに反映します。

### 状態機械とインシデント

```
Healthy ──▶ Warning ──▶ Incident ──▶ Recovery ──▶ Stable
               ▲                         │
               └──── problem returns ────┘
```

状態が変わるには、リスクがしきい値の上または下に一定時間とどまる必要があるので、短いスパイクではインシデントは開きません。インシデントはメンバー、タイムライン、担当者、根拠、調査結果、プラン、振り返りとともに SQLite に保存します。

---

## セキュリティ

### 権限レベル

権限の出どころはサーバーだけです。すべての API が必要な権限を宣言し、呼び出し元が見られない項目はサーバー側で取り除きます。

| レベル | 対象 | 見られるもの・できること |
|--------|------|--------------------------|
| 0 | ログインしていない訪問者と、管理者がこのレベルに下げたメンバー | クラスターの状態と形：リソース、イベント、メトリクス、ハードウェア、SLO、サービスの集計、AIOps、ログの件数 |
| 1 Viewer | 管理者が引き上げる | さらに内容：アプリケーションログの本文、トレース、環境変数の値、コマンド履歴、プロファイル、コードの変更、ノードやマシンで動いているプログラム、質問ページ |
| 2 Operator | 管理者が引き上げる | さらに変更と、認証情報を含みうる内容：Secret の一覧とキー、ConfigMap の内容、コンテナのログ、クラスター操作、プランの承認、調査の開始、インシデント対応と振り返り、通知（メールの送信設定は閲覧のみ）、SLO 目標、監査ログ、AI 設定の閲覧、記録された LLM のプロンプト |
| 3 Admin | 管理者が引き上げる | さらに Secret の内容とシステム設定：メンバーとレベル、メールの送信設定、AI 設定、GitHub、クラスターの登録 |

ログインしていない訪問者はレベル 0 です。このデータを見せたくない場合は、ネットワークの段階で Web のアドレスへのアクセスを制限してください。

### その他の対策

- **ログイン** — ローカルアカウント（パスワードはハッシュだけを保存。argon2id、以前のバージョンからのアカウントは次にログインするまで bcrypt）または OpenID Connect プロバイダー。入れるのはメンバー一覧にあるメールアドレスだけで、それが本人のものであることも必要です。届いた確認コードを入力するか、プロバイダーが確認済み（またはそのプロバイダーについて信頼するドメイン）であることで確かめます。1 つのメールアドレスで使えるログイン方法は 1 つです。どのメールアドレスを入力しても、コードを求めたときの応答は同じです。コードはハッシュだけを保存し、5 回間違えると使えなくなります。レベルとアカウントの状態はリクエストのたびにデータベースから読み、トークンの中身は信用しません。ログインの試行には回数の制限があります。受け付けた試行はすべて監査に記録し、制限を超えて拒否したものは記録しません。ほかの人の最初のパスワードを設定できる URL を出すとき、ほかの人のメールアドレスを変更するとき、管理者にするとき（一覧に追加するときも含む）、無効にした管理者を再び有効にするとき、サービスアカウントのトークンを発行するときは、管理者本人かどうかをもう一度確認します。
- **Secret** — Secret の値は Admin が求めたときにだけ Station 経由で読み取り、読み取りのたびに監査ログに書きます。AtlHyper 自身の認証情報はどのレベルにも表示せず、AtlHyper 自身のワークロードのイメージとレプリカ数は Web UI から変更できません。
- **監査** — ログイン、操作、プランの承認、設定の変更、機密性の高い内容の閲覧を監査に記録します。ログインしていない人が変更を繰り返し試みた場合、拒否した操作は 1 分ごとに最初の数回だけを 1 件ずつ記録し、残りは回数を書いた 1 件にまとめます。
- **保存する認証情報** — モデルの API キーと通知用の認証情報は `MASTER_ENCRYPTION_KEY` で暗号化して保存します。クラスタートークンとサービスアカウントのトークンはハッシュだけを保存し、発行時に一度だけ表示します。
- **AtlHyper 自身のテレメトリー** — `OTEL_EXPORTER_OTLP_ENDPOINT` を設定したとき、AtlHyper 自身がリクエストを受けるスパンにはクライアントのアドレスと UA を記録せず、送り出すログにはユーザー ID だけを載せます（ユーザー名、ロール、クライアントのアドレス、Station の生のエラーは載せません）。マスターの標準出力にはこれらが残り、コンテナーのログを読める人だけが見られます。誰がいつどこから何をしたかは監査で確認します。
- **Station** — Station のすべてのリクエストは自分のクラスターのトークンを付けます。有効なトークンのないリクエストは既定で拒否します。
- **外部プログラム** — MCP でつながったプログラムは読み取りしかできず、見えるのは許可した人がその時点で見られるものだけです。トークンは Master が発行し、ハッシュだけを保存して、呼び出しのたびにデータベースで確認します。切断、アカウントの無効化、レベルの引き下げは次の呼び出しから効きます。許可・拒否・切断と、すべてのツール呼び出しを、どのプログラムからかも含めて監査に記録します。
- **AI への出力** — 外部のモデルや MCP クライアントに渡すテキストは、送る前に認証情報らしい文字列を置き換えます。他のサービスから記録したプロンプトと応答は Operator 以上だけが見られ、閲覧のたびに監査に記録します。
- **コード** — コードに認証情報を書き込みません。認証情報はすべて環境変数か、暗号化して保存した設定から来ます。

---

## ライセンス

MIT

---

## リンク

- [GitHub リポジトリ](https://github.com/bukahou/atlhyper)
