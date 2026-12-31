# 把现在安装包装出来的 Station 改回以前的样子：先由 render-collector-config 写好配置、抄好账号，再跑官方采集器的镜像。
# 环境变量用安装包给采集器的同一份，只是挪到写配置的那一步。
def runtime: ["GOMEMLIMIT", "GOMAXPROCS"];

.spec.template.spec |= (
  (.containers[] | select(.name == "collector")) as $now
  | .initContainers = [{
      name: "render-collector-config", image: $now.image, imagePullPolicy: $now.imagePullPolicy, securityContext: $now.securityContext,
      args: ["render-collector-config", "--output", "/conf/collector.yaml"],
      env: ([$now.env[] | select(.name | IN(runtime[]) | not)] + [{name: "STATION_COLLECTOR_SECRETS_DIR", value: "/collector-accounts"}]),
      volumeMounts: ($now.volumeMounts + [{name: "collector-config", mountPath: "/conf"}, {name: "collector-accounts", mountPath: "/collector-accounts"}]),
      resources: {requests: {cpu: "10m", memory: "32Mi"}, limits: {memory: "128Mi"}}
    }] + .initContainers
  | (.containers[] | select(.name == "collector")) |= (
      .image = $official | .args = ["--config=/conf/collector.yaml"]
      | .env = [.env[] | select(.name | IN(runtime[]))]
      | .volumeMounts = [{name: "collector-config", mountPath: "/conf", readOnly: true}, {name: "collector-accounts", mountPath: "/collector-accounts", readOnly: true}]
    )
  | .initContainers |= map(if .name == "station" then .env |= map(select(.name != "STATION_COLLECTOR_RELOADS_ACCOUNTS")) else . end)
  | .volumes += [{name: "collector-config", emptyDir: {}}, {name: "collector-accounts", emptyDir: {medium: "Memory", sizeLimit: "1Mi"}}]
)
| del(.status)
