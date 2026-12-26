{{/* 内置的 ClickHouse 装不装 */}}
{{- define "atlhyper.ownClickhouse" -}}
{{- if and .Values.telemetry.enabled .Values.station.clickhouse.enabled }}true{{ end -}}
{{- end }}

{{/* 应用发数据的地址（OTLP gRPC） */}}
{{- define "atlhyper.otlpEndpoint" -}}
{{- printf "http://%s-otel-collector.%s.svc:4317" (include "atlhyper.fullname" .) .Release.Namespace -}}
{{- end }}

{{/* ClickHouse 原生协议的 host:port。内置的在同一个 Pod 里，走本机 */}}
{{- define "atlhyper.clickhouseAddress" -}}
{{- ternary "127.0.0.1:9000" .Values.station.clickhouse.externalEndpoint .Values.station.clickhouse.enabled -}}
{{- end }}

{{- define "atlhyper.stationClaim" -}}
{{- .Values.station.clickhouse.persistence.existingClaim | default (printf "%s-station-data" (include "atlhyper.fullname" .)) -}}
{{- end }}

{{/* 有没有 node-exporter 可抓：自带的，或节点上已有的 */}}
{{- define "atlhyper.hasNodeExporter" -}}
{{- if or .Values.agent.nodeExporter.enabled .Values.agent.nodeExporter.existingAddress }}true{{ end -}}
{{- end }}

{{/* 装不装 Agent：没有 node-exporter 可抓、不采 kubelet、也不收容器日志时，它没有事做 */}}
{{- define "atlhyper.hasAgent" -}}
{{- if and .Values.telemetry.enabled (or (include "atlhyper.hasNodeExporter" .) .Values.agent.kubelet.enabled .Values.agent.containerLogs.namespaces) }}true{{ end -}}
{{- end }}

{{/* Agent 采不采本机的 kubelet：采的话它有一个自己的账号 */}}
{{- define "atlhyper.agentReadsKubelet" -}}
{{- if and .Values.telemetry.enabled .Values.agent.kubelet.enabled }}true{{ end -}}
{{- end }}

{{/*
采集器自己限的内存（memory_limiter）：容器上限的几成，其中留一点给突增；快到时先拒收，而不是涨过去被系统终止。
没有上限时按默认的上限算。写法认不出时失败，⛔ 不悄悄用一个对不上的数。
参数：dict name=设置的名字 values=它的 values default=默认的上限 variable=变量名的前半 limit=几成 spike=突增几成
*/}}
{{- define "atlhyper.memoryLimiterEnv" -}}
{{- $max := ((.values.resources).limits).memory | default .default -}}
{{- $limit := include "atlhyper.shareInMiB" (list $max .limit) -}}
{{- if not $limit -}}
{{- fail (printf "%s.resources.limits.memory: %v is not understood. Write it with a unit, e.g. %s" .name $max .default) -}}
{{- end -}}
- name: {{ .variable }}_MEMORY_LIMIT_MIB
  value: {{ $limit | quote }}
- name: {{ .variable }}_MEMORY_SPIKE_MIB
  value: {{ include "atlhyper.shareInMiB" (list $max .spike) | quote }}
{{- end }}
