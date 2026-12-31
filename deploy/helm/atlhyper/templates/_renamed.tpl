{{/* 改过名字的设置：旧 → 新。按最长的前缀对，后面的部分照搬（controller.persistence.size → master.persistence.size） */}}
{{- define "atlhyper.renamedValues" -}}
controller: master
agent.imageTag: station.imageTag
agent.rbac: station.rbac
agent.extraEnv: station.extraEnv
agent.resources: station.resources
agent.nodeSelector: station.nodeSelector
agent.tolerations: station.tolerations
agent.affinity: station.affinity
clickhouse: station.clickhouse
clickhouse.retention: station.retention
clickhouse.nodeSelector: station.nodeSelector
clickhouse.tolerations: station.tolerations
clickhouse.affinity: station.affinity
collector: station.collector
collector.scrape.kubelet: agent.kubelet.enabled
collector.nodeSelector: station.nodeSelector
collector.tolerations: station.tolerations
collector.affinity: station.affinity
nodeExporter: agent.nodeExporter
nodeExporter.existingService.namespace: agent.nodeExporter.existingAddress (host:port seen from each node, instead of a Service)
nodeExporter.existingService.name: agent.nodeExporter.existingAddress (host:port seen from each node, instead of a Service)
{{- end }}

{{/* 去掉了的设置：旧的一段 → 为什么不用了。这一段下面写了什么都不用搬；比改名的那份更细的一段也写在这里（对得更长的算） */}}
{{- define "atlhyper.removedValues" -}}
web: the web UI is part of the Master now, leave it out
nodeExporter.image: the Agent reads the node itself, there is no such image any more
nodeExporter.resources: the Agent is one container now, use agent.collector.resources for all of it
agent.nodeExporter.image: the Agent reads the node itself, there is no such image any more
agent.nodeExporter.resources: the Agent is one container now, use agent.collector.resources for all of it
collector.image: the Collector is part of the Station image now, there is no such image any more
station.collector.image: the Collector is part of the Station image now, there is no such image any more
agent.ports.nodeExporter: the Agent reads the node without opening a port
{{- end }}

{{/* 一份设置里写了的每一项，一行一个 a.b.c；null 不算写了。参数：list 前缀 设置 */}}
{{- define "atlhyper.leafPaths" -}}
{{- $prefix := index . 0 -}}
{{- range $key, $value := index . 1 -}}
{{- if and (kindIs "map" $value) $value -}}
{{- include "atlhyper.leafPaths" (list (printf "%s%s." $prefix $key) $value) -}}
{{- else if not (kindIs "invalid" $value) -}}
{{- printf "%s%s\n" $prefix $key -}}
{{- end -}}
{{- end -}}
{{- end }}

{{/*
写了旧名字、去掉了的设置就失败，一次说全。⛔ 不当没写：否则装出来的是默认值，用户以为自己的设置还在。
由 atlhyper.fullname 调用，它是每个模板最先用到的：helm upgrade --reuse-values 会拿旧版的默认值整个顶替新版的，
.Values.master 不存在，要赶在模板取它的字段、报空指针之前说清楚
*/}}
{{- define "atlhyper.rejectRenamedValues" -}}
{{- $renamed := include "atlhyper.renamedValues" . | fromYaml -}}
{{- $removed := include "atlhyper.removedValues" . | fromYaml -}}
{{- $old := pick .Values "controller" "agent" "station" "clickhouse" "collector" "nodeExporter" "web" -}}
{{- $found := list -}}
{{- range $path := include "atlhyper.leafPaths" (list "" $old) | trim | splitList "\n" -}}
{{- $match := "" -}}
{{- range $from, $_ := $renamed -}}
{{- if and (hasPrefix (printf "%s." $from) (printf "%s." $path)) (gt (len $from) (len $match)) -}}
{{- $match = $from -}}
{{- end -}}
{{- end -}}
{{- $gone := "" -}}
{{- $goneLength := 0 -}}
{{- range $from, $why := $removed -}}
{{- if and (hasPrefix (printf "%s." $from) (printf "%s." $path)) (gt (len $from) $goneLength) -}}
{{- $gone = $why -}}
{{- $goneLength = len $from -}}
{{- end -}}
{{- end -}}
{{- if gt $goneLength (len $match) -}}
{{- $found = append $found (printf "  %s -> none (%s)" $path $gone) -}}
{{- else if $match -}}
{{- $found = append $found (printf "  %s -> %s%s" $path (get $renamed $match) (trimPrefix $match $path)) -}}
{{- end -}}
{{- end -}}
{{- if $found -}}
{{- fail (printf "\n\nThese values have new names, or are gone. Write them under the new name, leave out the ones that are gone:\n\n%s\n\nUpgrading from v3 (the whole procedure is in the README, \"Upgrade from v3\"): save the values you set to a file with\n\n  helm get values <release> -n <namespace> -o yaml > my-values.yaml\n\nrename them there, take out image.tag and every imageTag, and upgrade with \"-f my-values.yaml --reset-values\". --reuse-values and --reset-then-reuse-values bring the old names back.\n" (join "\n" $found)) -}}
{{- end -}}
{{- end }}
