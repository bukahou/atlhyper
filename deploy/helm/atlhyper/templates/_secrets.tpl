{{/*
密钥只在第一次安装时生成；之后每次渲染都从集群里读回原来的。
换了加密密钥，库里存的凭据就解不开；换了签名密钥，所有人被登出；换了令牌，Agent 被拒收。
所以读不到原来的那一份时一律让渲染失败，⛔ 不悄悄生成新的：
  - 渲染时连不上集群（helm template、Argo CD）：不知道原来有没有
  - 升级时找不到原来的 Secret，或里面缺了项
  - 主控的数据卷还在、Secret 没了（卸载后只删了 Secret 再装）
*/}}
{{- define "atlhyper.secretName" -}}
{{- .Values.secrets.existingSecret | default (printf "%s-secrets" (include "atlhyper.fullname" .)) -}}
{{- end }}

{{- define "atlhyper.controllerClaim" -}}
{{- .Values.master.persistence.existingClaim | default (printf "%s-controller-data" (include "atlhyper.fullname" .)) -}}
{{- end }}

{{/* Secret 的 data 段。一次渲染里只算一次：第一次安装时是随机生成的，写进 Secret 的与算校验和的要是同一份 */}}
{{- define "atlhyper.secretData" -}}
{{- if not (hasKey .Values "renderedSecretData") -}}
{{- $_ := set .Values "renderedSecretData" (include "atlhyper.readOrGenerateSecretData" .) -}}
{{- end -}}
{{- .Values.renderedSecretData -}}
{{- end }}

{{/*
用到 Secret 的 Pod 带上它的校验和：密钥在容器启动时读进环境变量，Secret 改了要重建 Pod 才换。
整份一起算，不单独算外接 ClickHouse 的密码：别的几项是随机的长串，拿校验和试不出短密码。
用自己的 Secret 时读不到内容，不写
*/}}
{{- define "atlhyper.secretChecksum" -}}
{{- if not .Values.secrets.existingSecret -}}
checksum/secret: {{ include "atlhyper.secretData" . | sha256sum }}
{{- end -}}
{{- end }}

{{- define "atlhyper.readOrGenerateSecretData" -}}
{{- $name := include "atlhyper.secretName" . -}}
{{- $ns := .Release.Namespace -}}
{{- if not (lookup "v1" "Namespace" "" "kube-system") -}}
{{- fail "secrets.existingSecret is required when the chart is rendered without access to the cluster (helm template, Argo CD, --dry-run=client): otherwise every render would generate new keys. Create a Secret with the keys listed in values.yaml and pass its name. To preview an install, use --dry-run=server." -}}
{{- end -}}
{{- $keys := list "MASTER_ADMIN_PASSWORD" "MASTER_JWT_SECRET" "MASTER_ENCRYPTION_KEY" "AGENT_MASTER_TOKEN" "CLICKHOUSE_PASSWORD" -}}
{{- $values := dict -}}
{{- with lookup "v1" "Secret" $ns $name -}}
{{- $found := .data | default dict -}}
{{- range $keys -}}
{{- if not (get $found .) -}}
{{- fail (printf "Secret %s/%s exists but has no %s. Restore it; the chart does not generate a new one for an existing installation." $ns $name .) -}}
{{- end -}}
{{- $_ := set $values . (get $found .) -}}
{{- end -}}
{{- else -}}
{{- $claim := include "atlhyper.controllerClaim" . -}}
{{- $ownClaim := not .Values.master.persistence.existingClaim -}}
{{- $claimFound := lookup "v1" "PersistentVolumeClaim" $ns $claim -}}
{{- if and .Release.IsUpgrade $ownClaim (not $claimFound) -}}
{{- /* 第一次安装在建 Secret 之前就失败时，再跑 helm upgrade --install 也算升级，这时没有什么可恢复的 */ -}}
{{- fail (printf "Neither the Secret %s/%s nor the volume %s of this release exists. If the first installation failed before creating them, start over: helm uninstall %s --namespace %s, then install again. If they were deleted, restore both; the chart does not generate new keys for an existing installation." $ns $name $claim .Release.Name $ns) -}}
{{- end -}}
{{- if .Release.IsUpgrade -}}
{{- fail (printf "Secret %s/%s of this release is gone. Restore it, or pass a Secret with the same keys in secrets.existingSecret; new keys would lock out the stored credentials and the Agent." $ns $name) -}}
{{- end -}}
{{- if and $ownClaim $claimFound -}}
{{- fail (printf "The volume %s/%s of an earlier installation is still there, but its Secret %s is gone. Restore the Secret, or delete the volume to start from scratch." $ns $claim $name) -}}
{{- end -}}
{{- $_ := set $values "MASTER_ADMIN_PASSWORD" (randAlphaNum 24 | b64enc) -}}
{{- $_ := set $values "MASTER_JWT_SECRET" (randAlphaNum 48 | b64enc) -}}
{{- $_ := set $values "MASTER_ENCRYPTION_KEY" (randAlphaNum 48 | b64enc) -}}
{{- $_ := set $values "AGENT_MASTER_TOKEN" (printf "atlk_%s" (randAlphaNum 43) | b64enc) -}}
{{- $_ := set $values "CLICKHOUSE_PASSWORD" (randAlphaNum 32 | b64enc) -}}
{{- end -}}
{{- if and .Values.telemetry.enabled (not .Values.station.clickhouse.enabled) .Values.station.clickhouse.externalPassword -}}
{{- $_ := set $values "CLICKHOUSE_PASSWORD" (.Values.station.clickhouse.externalPassword | b64enc) -}}
{{- end -}}
{{- toYaml $values -}}
{{- end }}
