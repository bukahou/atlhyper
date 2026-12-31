{{/* 内置的 ClickHouse 装不装 */}}
{{- define "atlhyper.ownClickhouse" -}}
{{- if and .Values.telemetry.enabled .Values.station.clickhouse.enabled }}true{{ end -}}
{{- end }}

{{/* 应用发数据的地址（OTLP gRPC） */}}
{{- define "atlhyper.otlpEndpoint" -}}
{{- printf "http://%s-otel-collector.%s.svc:4317" (include "atlhyper.fullname" .) .Release.Namespace -}}
{{- end }}

{{/* Agent 自己往哪送（OTLP/HTTP）。⛔ 不用应用的那个地址：它可能就指着 Agent */}}
{{- define "atlhyper.stationIntake" -}}
{{- printf "http://%s-station.%s.svc:4318" (include "atlhyper.fullname" .) .Release.Namespace -}}
{{- end }}

{{/* Agent 收不收本节点上的应用送来的；应用现在是不是送给它（prepare 是收得了、还没有换过去） */}}
{{- define "atlhyper.agentTakesApps" -}}
{{- if and (include "atlhyper.hasAgent" .) (ne .Values.agent.applications.route "station") }}true{{ end -}}
{{- end }}
{{- define "atlhyper.appsViaAgent" -}}
{{- if and (include "atlhyper.hasAgent" .) (eq .Values.agent.applications.route "agent") }}true{{ end -}}
{{- end }}

{{/*
收应用数据的 Agent 另带这个标签，应用的 Service 按它选：升级时一台一台换，还没有换到的那几台上的旧 Agent 没有开口，不能选进来。
⛔ 不写进 DaemonSet 自己的选择器：那个装完就不能改
*/}}
{{- define "atlhyper.takesAppsLabel" -}}
atlhyper.io/takes-applications: "true"
{{- end }}

{{/* 装不了 Agent 的节点，逗号分开：Windows、虚拟节点。只渲染、不连集群时读不到，为空 */}}
{{- define "atlhyper.nodesWithoutAgent" -}}
{{- $names := list -}}
{{- range (lookup "v1" "Node" "" "").items -}}
{{- $labels := .metadata.labels | default dict -}}
{{- if or (ne (get $labels "kubernetes.io/os" | default "linux") "linux") (eq (get $labels "type") "virtual-kubelet") (eq (get $labels "eks.amazonaws.com/compute-type") "fargate") -}}
{{- $names = append $names .metadata.name -}}
{{- end -}}
{{- end -}}
{{- if gt (len $names) 5 -}}
{{- join ", " (slice $names 0 5) }} and {{ sub (len $names) 5 }} more
{{- else -}}
{{- join ", " $names -}}
{{- end -}}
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

{{/* 每台节点上另放一个有特权的小程序读盘的健康。Agent 自己读这台节点时才有人送 */}}
{{- define "atlhyper.readsDiskHealth" -}}
{{- if and (include "atlhyper.hasAgent" .) .Values.agent.nodeExporter.enabled .Values.agent.diskHealth.enabled }}true{{ end -}}
{{- end }}

{{/* 两边在节点上用的同一个目录 */}}
{{- define "atlhyper.diskHealthDir" -}}
/var/lib/atlhyper-disks/{{ .Release.Namespace }}_{{ .Release.Name }}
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
