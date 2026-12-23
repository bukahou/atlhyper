{{/* 对象名的前缀：带上安装名，同一个集群装两份不撞。截到 40 个字符，给后缀与 K8s 自己加的后缀留位置 */}}
{{- define "atlhyper.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 40 | trimSuffix "-" -}}
{{- else if contains .Chart.Name .Release.Name -}}
{{- .Release.Name | trunc 40 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 40 | trimSuffix "-" -}}
{{- end -}}
{{- end }}

{{/* 集群级的名字（ClusterRole 等）另带命名空间：两个命名空间里可以有同名的安装 */}}
{{- define "atlhyper.clusterName" -}}
{{- printf "%s-%s" .Release.Namespace (include "atlhyper.fullname" .) -}}
{{- end }}

{{/* 选择器标签：装完就不能改，⛔ 不放版本。参数：list . "组件" */}}
{{- define "atlhyper.selectorLabels" -}}
{{- $root := index . 0 -}}
app.kubernetes.io/name: {{ $root.Chart.Name }}
app.kubernetes.io/instance: {{ $root.Release.Name }}
app.kubernetes.io/component: {{ index . 1 }}
{{- end }}

{{- define "atlhyper.labels" -}}
{{- $root := index . 0 -}}
{{ include "atlhyper.selectorLabels" . }}
app.kubernetes.io/managed-by: {{ $root.Release.Service }}
helm.sh/chart: {{ printf "%s-%s" $root.Chart.Name $root.Chart.Version | replace "+" "_" }}
{{- end }}

{{/* AtlHyper 自己三个镜像的地址。参数：list . "组件"；标签的取法：组件的 imageTag → image.tag → appVersion */}}
{{- define "atlhyper.image" -}}
{{- $root := index . 0 -}}
{{- $component := index . 1 -}}
{{- $own := (index $root.Values $component).imageTag -}}
{{- $tag := coalesce $own $root.Values.image.tag $root.Chart.AppVersion -}}
{{- if not $tag -}}
{{- fail "image.tag is required: pick a published tag, e.g. --set image.tag=v1.0.0-abc1234. This chart does not fall back to \"latest\"." -}}
{{- end -}}
{{- printf "%s/%s-%s:%s" $root.Values.image.registry $root.Values.image.repository $component $tag -}}
{{- end }}

{{/* 引用密钥里的一项。参数：list . "键" */}}
{{- define "atlhyper.secretRef" -}}
valueFrom: { secretKeyRef: { name: {{ include "atlhyper.secretName" (index . 0) }}, key: {{ index . 1 }} } }
{{- end }}

{{/* 自己所在的命名空间与 Pod：报 OpenTelemetry 时带上，Agent 还靠它认出自己在哪台节点 */}}
{{- define "atlhyper.podIdentityEnv" -}}
- name: POD_NAMESPACE
  valueFrom: { fieldRef: { fieldPath: metadata.namespace } }
- name: POD_NAME
  valueFrom: { fieldRef: { fieldPath: metadata.name } }
{{- end }}

{{/* 不需要任何特权的容器 */}}
{{- define "atlhyper.containerSecurity" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
capabilities: { drop: [ALL] }
{{- end }}

{{/* Pod 级的安全设置。参数：运行身份的 uid（组相同），要与镜像里的一致 */}}
{{- define "atlhyper.podSecurity" -}}
runAsNonRoot: true
runAsUser: {{ . }}
runAsGroup: {{ . }}
seccompProfile: { type: RuntimeDefault }
{{- end }}

{{/* 挂了存储卷的另加：卷建好时一般归 root，把它的组换成运行身份才写得进去；已经是的不再逐个文件改 */}}
{{- define "atlhyper.volumeOwner" -}}
fsGroup: {{ . }}
fsGroupChangePolicy: OnRootMismatch
{{- end }}

{{/* 调度设置。参数：组件的 values */}}
{{- define "atlhyper.scheduling" -}}
{{- with .nodeSelector }}
nodeSelector: {{- toYaml . | nindent 2 }}
{{- end }}
{{- with .tolerations }}
tolerations: {{- toYaml . | nindent 2 }}
{{- end }}
{{- with .affinity }}
affinity: {{- toYaml . | nindent 2 }}
{{- end }}
{{- end }}

{{- define "atlhyper.imagePullSecrets" -}}
{{- with .Values.imagePullSecrets }}
imagePullSecrets: {{- toYaml . | nindent 2 }}
{{- end }}
{{- end }}

{{- define "atlhyper.storageClass" -}}
{{- with .Values.persistence.storageClass }}
storageClassName: {{ . | quote }}
{{- end }}
{{- end }}

{{/* 采集器接收应用数据的地址（OTLP gRPC） */}}
{{- define "atlhyper.otlpEndpoint" -}}
{{- printf "http://%s-otel-collector.%s.svc:4317" (include "atlhyper.fullname" .) .Release.Namespace -}}
{{- end }}

{{/* ClickHouse 原生协议的 host:port */}}
{{- define "atlhyper.clickhouseAddress" -}}
{{- if .Values.clickhouse.enabled -}}
{{- printf "%s-clickhouse.%s.svc:9000" (include "atlhyper.fullname" .) .Release.Namespace -}}
{{- else -}}
{{- .Values.clickhouse.externalEndpoint -}}
{{- end -}}
{{- end }}

{{- define "atlhyper.clickhouseUser" -}}
{{- if .Values.clickhouse.enabled }}default{{ else }}{{ .Values.clickhouse.externalUsername }}{{ end -}}
{{- end }}

{{/* 采集器去哪个 Service 找 node-exporter：自己装的，或指定的已有的；都没有时为空（不抓） */}}
{{- define "atlhyper.nodeExporterService" -}}
{{- if .Values.nodeExporter.enabled }}
namespace: {{ .Release.Namespace }}
name: {{ include "atlhyper.fullname" . }}-node-exporter
{{- else if .Values.nodeExporter.existingService.name }}
namespace: {{ .Values.nodeExporter.existingService.namespace }}
name: {{ .Values.nodeExporter.existingService.name }}
{{- end }}
{{- end }}
