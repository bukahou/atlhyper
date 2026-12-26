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

{{/*
采集器自己限的内存（memory_limiter）：容器上限的七成，其中一成半留给突增；快到时先拒收，而不是涨过去被系统终止。
没有上限时按默认的 3Gi 算。写法认不出时失败，⛔ 不悄悄用一个对不上的数。参数：采集器的 values
*/}}
{{- define "atlhyper.collectorMemoryEnv" -}}
{{- $limit := ((.resources).limits).memory | default "3Gi" -}}
{{- $total := include "atlhyper.shareInMiB" (list $limit 0.7) -}}
{{- if not $total -}}
{{- fail (printf "station.collector.resources.limits.memory: %v is not understood. Write it with a unit, e.g. 3Gi" $limit) -}}
{{- end -}}
- name: STATION_COLLECTOR_MEMORY_LIMIT_MIB
  value: {{ $total | quote }}
- name: STATION_COLLECTOR_MEMORY_SPIKE_MIB
  value: {{ include "atlhyper.shareInMiB" (list $limit 0.15) | quote }}
{{- end }}
