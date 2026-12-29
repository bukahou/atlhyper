{{/*
size：一档一档的申请与上限。small 给一台 4 GB 左右的机器：申请合计约 0.8 GiB（标准那一档约 2.8 GiB）。
只换用户没有改过的那几项：与标准那一档（values.yaml 里的默认值）一样的算没改过。存储卷不在里面：装好之后 K8s 不让它变小。
*/}}
{{- define "atlhyper.standardSize" -}}
master:
  resources:
    requests: { cpu: 250m, memory: 128Mi }
    limits: { cpu: "1", memory: 512Mi }
station:
  resources:
    requests: { cpu: 50m, memory: 64Mi }
    limits: { memory: 512Mi }
  collector:
    resources:
      requests: { cpu: 200m, memory: 512Mi }
      limits: { cpu: "3", memory: 3Gi }
  clickhouse:
    resources:
      requests: { cpu: 500m, memory: 2Gi }
      limits: { cpu: "6", memory: 8Gi }
agent:
  nodeExporter:
    resources:
      requests: { cpu: 50m, memory: 32Mi }
      limits: { cpu: "1", memory: 128Mi }
  collector:
    resources:
      requests: { cpu: 20m, memory: 96Mi }
      limits: { cpu: 500m, memory: 256Mi }
{{- end }}

{{- define "atlhyper.smallSize" -}}
master:
  resources:
    requests: { cpu: 50m, memory: 64Mi }
    limits: { cpu: "1", memory: 256Mi }
station:
  resources:
    requests: { cpu: 25m, memory: 64Mi }
    limits: { memory: 256Mi }
  collector:
    resources:
      requests: { cpu: 50m, memory: 128Mi }
      limits: { cpu: "1", memory: 512Mi }
  clickhouse:
    resources:
      requests: { cpu: 100m, memory: 448Mi }
      limits: { cpu: "2", memory: 1536Mi }
agent:
  nodeExporter:
    resources:
      requests: { cpu: 10m, memory: 24Mi }
      limits: { cpu: "1", memory: 64Mi }
  collector:
    resources:
      requests: { cpu: 10m, memory: 64Mi }
      limits: { cpu: 500m, memory: 192Mi }
{{- end }}

{{/* 换成 small 那一档。改的是 .Values 本身，每个模板开头都会经过这里；换过一次之后与标准的不一样，再来一次什么都不改 */}}
{{- define "atlhyper.applySize" -}}
{{- if eq .Values.size "small" -}}
{{- include "atlhyper.replaceUntouched" (list .Values (include "atlhyper.standardSize" . | fromYaml) (include "atlhyper.smallSize" . | fromYaml)) -}}
{{- end -}}
{{- end }}

{{/* 参数：list 用户的设置 标准的 换成的。用户整段去掉的（null）不动 */}}
{{- define "atlhyper.replaceUntouched" -}}
{{- $values := index . 0 -}}
{{- $standard := index . 1 -}}
{{- range $key, $new := index . 2 -}}
{{- $current := get $values $key -}}
{{- if and (kindIs "map" $new) (kindIs "map" $current) -}}
{{- include "atlhyper.replaceUntouched" (list $current (get $standard $key) $new) -}}
{{- else if and (hasKey $values $key) (eq (toString $current) (toString (get $standard $key))) -}}
{{- $_ := set $values $key $new -}}
{{- end -}}
{{- end -}}
{{- end }}
