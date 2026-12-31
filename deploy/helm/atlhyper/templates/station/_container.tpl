{{/* 采集器主动去抓哪几样。ciliumEnvoy 写 auto 与 true 一样：入口那一项开着时，集群里没有的几种不占资源 */}}
{{- define "atlhyper.scrapeEnv" -}}
{{- with .Values.station.collector.scrape -}}
- name: STATION_SCRAPE_INGRESS
  value: {{ ne (toString .ingress) "false" | quote }}
- name: STATION_SCRAPE_CILIUM_ENVOY
  value: {{ ne (toString .ciliumEnvoy) "false" | quote }}
- name: STATION_SCRAPE_CILIUM_DROPS
  value: {{ .ciliumDrops | quote }}
- name: STATION_SCRAPE_MIDDLEWARE
  value: {{ ne (toString .middleware) "false" | quote }}
{{- end -}}
{{- end }}

{{/* 名字定死：页面上给的命令、说明书写的都是这一个，与代码里的 middleware.AccountsSecret 一样 */}}
{{- define "atlhyper.middlewareAccountsSecret" -}}atlhyper-middleware{{- end }}

{{/* 账号挂在哪。采集器与 Station 读的是同一处 */}}
{{- define "atlhyper.middlewareAccountsEnv" -}}
- name: STATION_MIDDLEWARE_ACCOUNTS_DIR
  value: /middleware-accounts
{{- end }}

{{/*
Station 自己的容器。装了遥测时排在存储前面、是 sidecar；没有装时 Pod 里只有它，是主容器
*/}}
{{- define "atlhyper.stationContainer" -}}
{{- $clickhouse := include "atlhyper.ownClickhouse" . -}}
- name: station
  image: {{ include "atlhyper.image" (list . "station" .Values.station) }}
  imagePullPolicy: {{ .Values.image.pullPolicy }}
  {{- if .Values.telemetry.enabled }}
  restartPolicy: Always # sidecar。⛔ 不加启动探针：没过之前后面的都不起，Station 出一点问题就会挡住存储
  {{- end }}
  securityContext: {{- include "atlhyper.containerSecurity" . | nindent 4 }}
  ports:
    - { name: health, containerPort: 8082 }
  env:
    - name: AGENT_CLUSTER_ID
      value: {{ .Values.clusterId | quote }}
    - name: AGENT_MASTER_URL
      value: http://{{ include "atlhyper.fullname" . }}-controller:8081
    - name: AGENT_MASTER_TOKEN
      {{- include "atlhyper.secretRef" (list . "AGENT_MASTER_TOKEN") | nindent 6 }}
    {{- if .Values.telemetry.enabled }}
    {{- if $clickhouse }}
    - name: AGENT_CLICKHOUSE_ENDPOINT
      value: clickhouse://{{ include "atlhyper.clickhouseAddress" . }}
    {{- else }}
    - name: CLICKHOUSE_PASSWORD
      {{- include "atlhyper.secretRef" (list . "CLICKHOUSE_PASSWORD") | nindent 6 }}
    # $(…) 由 K8s 换成上面那一项，密码不出现在清单里
    - name: AGENT_CLICKHOUSE_ENDPOINT
      value: clickhouse://{{ .Values.station.clickhouse.externalUsername }}:$(CLICKHOUSE_PASSWORD)@{{ include "atlhyper.clickhouseAddress" . }}
    {{- end }}
    - name: AGENT_CLICKHOUSE_DATABASE
      value: {{ .Values.station.clickhouse.database | quote }}
    # 新到的数据先在 ClickHouse 的内存里留多久再写到盘上。外接的 ClickHouse 不改它的表
    - name: AGENT_CLICKHOUSE_HOLD
      value: {{ if $clickhouse }}{{ .Values.station.clickhouse.holdInMemory | quote }}{{ else }}"0s"{{ end }}
    {{- if $clickhouse }}
    {{- /* 一条查询最多用 ClickHouse 内存上限的一半：到了只有这一条失败，别的照常 */}}
    {{- with ((.Values.station.clickhouse.resources).limits).memory }}
    {{- with include "atlhyper.shareInMiB" (list . 0.5) }}
    - name: AGENT_CLICKHOUSE_QUERY_MEMORY_MIB
      value: {{ . | quote }}
    {{- end }}
    {{- end }}
    {{- end }}
    # 隔这么久才第一次核对该采的采到了没有：每台节点上的 Agent 一台一台换，一启动就查会把还没送到的报成没有采
    - name: AGENT_CONTRACT_CHECK_DELAY
      value: 5m
    # 各台节点上的 Agent 收哪些命名空间的容器日志：环境体检据此分清是没有设、还是设了没收到。一个都没设写 -（空的变量等于没有告诉它）
    - name: AGENT_CONTAINER_LOG_NAMESPACES
      value: {{ join "," .Values.agent.containerLogs.namespaces | default "-" | quote }}
    # 与采集器同一份：没收到数据时分得清是没有开、还是开了没抓到
    {{- include "atlhyper.scrapeEnv" . | nindent 4 }}
    {{- include "atlhyper.middlewareAccountsEnv" . | nindent 4 }}
    # 采集器自己会重读那些账号：换了不用重启，页面上就不写那一步
    - name: STATION_COLLECTOR_RELOADS_ACCOUNTS
      value: "true"
    {{- if include "atlhyper.hasNodeExporter" . }}
    # 各台节点上的 Agent 会送节点指标来：5 分钟还一次都没收到，就说是送不到，不当成没有装
    - name: AGENT_NODE_AGENTS_INSTALLED
      value: "true"
    {{- end }}
    # 外部探测的结果发给同一个 Pod 里的采集器
    - name: OTEL_EXPORTER_OTLP_ENDPOINT
      value: http://127.0.0.1:4317
    {{- end }}
    {{- include "atlhyper.podIdentityEnv" . | nindent 4 }}
    {{- with include "atlhyper.goMemLimitEnv" .Values.station }}
    {{- . | nindent 4 }}
    {{- end }}
    {{- with .Values.station.extraEnv }}
    {{- toYaml . | nindent 4 }}
    {{- end }}
  {{- if .Values.telemetry.enabled }}
  volumeMounts:
    - { name: middleware-accounts, mountPath: /middleware-accounts, readOnly: true }
  {{- end }}
  livenessProbe:
    httpGet: { path: /health, port: health }
    initialDelaySeconds: 10
    periodSeconds: 30
  readinessProbe:
    httpGet: { path: /health, port: health }
    initialDelaySeconds: 5
    periodSeconds: 10
  resources: {{- toYaml .Values.station.resources | nindent 4 }}
{{- end }}
