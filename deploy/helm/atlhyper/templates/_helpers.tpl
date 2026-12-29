{{/*
对象名的前缀：带上安装名，同一个集群装两份不撞。截到 40 个字符，给后缀与 K8s 自己加的后缀留位置。
⛔ 不提供另起名字的设置：数据卷也用这个名字，升级时一改就换成一个空的库，而只渲染不连集群的（Argo CD）看不出来
*/}}
{{- define "atlhyper.fullname" -}}
{{- include "atlhyper.rejectRenamedValues" . -}}
{{- include "atlhyper.applySize" . -}}
{{- if contains .Chart.Name .Release.Name -}}
{{- .Release.Name | trunc 40 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 40 | trimSuffix "-" -}}
{{- end -}}
{{- end }}

{{/* 集群级的名字（ClusterRole 等）另带命名空间：两个命名空间里可以有同名的安装。用点隔开：命名空间的名字里不能有点，
连字符两边都可以有，用它隔的话 shop 里的 dev 与 shop-dev 里的 atlhyper 会得到同一个名字 */}}
{{- define "atlhyper.clusterName" -}}
{{- printf "%s.%s" .Release.Namespace (include "atlhyper.fullname" .) -}}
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

{{/* AtlHyper 自己两个镜像的地址。参数：list . "镜像名的后缀" 组件的values；标签的取法：组件的 imageTag → image.tag → appVersion */}}
{{- define "atlhyper.image" -}}
{{- $root := index . 0 -}}
{{- $tag := coalesce (index . 2).imageTag $root.Values.image.tag $root.Chart.AppVersion -}}
{{- printf "%s/%s-%s:%s" $root.Values.image.registry $root.Values.image.repository (index . 1) $tag -}}
{{- end }}

{{/* 引用密钥里的一项。参数：list . "键" */}}
{{- define "atlhyper.secretRef" -}}
valueFrom: { secretKeyRef: { name: {{ include "atlhyper.secretName" (index . 0) }}, key: {{ index . 1 }} } }
{{- end }}

{{/* 自己所在的命名空间与 Pod：报 OpenTelemetry 时带上，Station 还靠它认出自己在哪台节点 */}}
{{- define "atlhyper.podIdentityEnv" -}}
- name: POD_NAMESPACE
  valueFrom: { fieldRef: { fieldPath: metadata.namespace } }
- name: POD_NAME
  valueFrom: { fieldRef: { fieldPath: metadata.name } }
{{- end }}

{{/* 一个内存量（K8s 的写法，如 3Gi）的几成是多少 MiB；少见的写法（如 1e9）认不出时为空。参数：list 内存量 几成 */}}
{{- define "atlhyper.shareInMiB" -}}
{{- $limit := index . 0 -}}
{{- $text := ternary (printf "%.0f" (float64 $limit)) (toString $limit) (kindIs "float64" $limit) -}}
{{- $number := regexFind "^[0-9]+([.][0-9]+)?" $text -}}
{{- $units := dict "" 1.0 "k" 1e3 "M" 1e6 "G" 1e9 "T" 1e12 "Ki" 1024.0 "Mi" 1048576.0 "Gi" 1073741824.0 "Ti" 1099511627776.0 -}}
{{- $unit := trimPrefix $number $text -}}
{{- if and $number (hasKey $units $unit) -}}
{{- printf "%d" (divf (mulf (float64 $number) (get $units $unit) (index . 1)) 1048576.0 | int64) -}}
{{- end -}}
{{- end }}

{{/* Go 程序的内存目标（GOMEMLIMIT）：容器内存上限的九成，用户改了上限跟着变。快到顶时多回收几次，而不是一口气涨过去被系统终止。
     没有上限、用户在 extraEnv 里自己写了、或上限用的是少见的写法时不设。参数：组件的 values */}}
{{- define "atlhyper.goMemLimitEnv" -}}
{{- $own := false -}}
{{- range .extraEnv }}{{ if eq .name "GOMEMLIMIT" }}{{ $own = true }}{{ end }}{{ end -}}
{{- $limit := ((.resources).limits).memory -}}
{{- if and $limit (not $own) -}}
{{- with include "atlhyper.shareInMiB" (list $limit 0.9) -}}
- name: GOMEMLIMIT
  value: {{ . }}MiB
{{- end -}}
{{- end -}}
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

{{/* 只上 Linux 的节点（镜像都是 Linux 的），另加用户自己写的。参数：nodeSelector */}}
{{- define "atlhyper.nodeSelector" -}}
nodeSelector: {{- merge (deepCopy (default dict .)) (dict "kubernetes.io/os" "linux") | toYaml | nindent 2 }}
{{- end }}

{{/* 调度设置。参数：组件的 values */}}
{{- define "atlhyper.scheduling" -}}
{{ include "atlhyper.nodeSelector" .nodeSelector }}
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
