#!/usr/bin/env bash
# up.sh <traefik|ingress-nginx|cilium|machine|machine-<第几份>|<入口>-old> <镜像目录>
#
# 在这台机器上起一个 k3s，装上这一种入口、几个小应用和仓里的 AtlHyper（size=small）；machine 只装 AtlHyper，留给「外面的机器」那一份测试。只在流水线的机器上用：要 root，会改网络。
# 镜像目录里是 docker save 出来的三个：atlhyper-controller、atlhyper-station、shop，标签都是 ci（仓库写 example.test）。
# 从外面下载的都钉住版本、核对校验和；别的镜像由 k3s 照安装包写着的去拉。
set -euo pipefail

entry=${1%-[0-9]} # 「外面的机器」分几份跑，每一份起的集群一样
entry=${entry%-old} # Station 照以前的清单装，见最后一步
images=$2
here=$(cd "$(dirname "$0")" && pwd)
chart=$here/../../deploy/helm/atlhyper
downloads=$(mktemp -d)

k3s_version=v1.35.12+k3s1
k3s_sha256=441bc6a6df0a6a6dae20a7519ac574b4c460676c5e910bdfe4e4218c74e33d24
nginx_version=4.15.1 # 安装包的版本
nginx_sha256=3eff0bd18151d6e6b1c441463410571443dda1ac78292cb189346628de784f0c
cilium_version=1.20.6
cilium_sha256=f7039072dc5b78e038aa6327deb37f6e74f9a0a659b9a2113e9616aab750d46a
gateway_api_version=v1.6.1 # Cilium 这个版本要的
gateway_api_sha256=24d931f22abd8e40c973264319ead7cfa09d0fb7716b7ab1ee2ff174cb063a73

step() { echo; echo "=== $(date -u +%T) $*"; }

# check <文件> <sha256>
check() { echo "$2  $1" | sha256sum --check --quiet; }

# fetch <网址> <sha256>：下载、核对，说出放在哪里
fetch() {
  local file=$downloads/${1##*/}
  curl --fail --silent --show-error --location --retry 5 --retry-all-errors --output "$file" "$1"
  check "$file" "$2"
  echo "$file"
}

# wait_for <等多久（秒）> <命令…>：命令成功才往下
wait_for() {
  local deadline=$((SECONDS + $1))
  shift
  until "$@" >/dev/null 2>&1; do
    ((SECONDS < deadline)) || { echo "没等到：$*" >&2; return 1; }
    sleep 3
  done
}

case $entry in
  traefik) k3s_args=() ;;
  machine) k3s_args=(--disable=traefik) ;;
  ingress-nginx) k3s_args=(--disable=traefik) ;;
  cilium) k3s_args=(--disable=traefik --flannel-backend=none --disable-network-policy --disable-kube-proxy) ;;
  *) echo "不认得的入口：$entry" >&2; exit 2 ;;
esac

step "k3s $k3s_version"
binary=$(fetch "https://github.com/k3s-io/k3s/releases/download/${k3s_version/+/%2B}/k3s" "$k3s_sha256")
sudo install -m 0755 "$binary" /usr/local/bin/k3s
sudo mkdir -p /var/lib/rancher/k3s/agent/images
sudo cp "$images"/*.tar /var/lib/rancher/k3s/agent/images/
sudo systemd-run --quiet --unit=k3s --property=Delegate=yes --property=KillMode=process --property=LimitNOFILE=1048576 \
  /usr/local/bin/k3s server --write-kubeconfig-mode=0644 "${k3s_args[@]}"
export KUBECONFIG=/etc/rancher/k3s/k3s.yaml
wait_for 180 kubectl get node --output=name
wait_for 60 sh -c 'kubectl get node --output=name | grep -q node/'
node_ip=$(kubectl get node --output 'jsonpath={.items[0].status.addresses[?(@.type=="InternalIP")].address}')

step "入口：$entry"
case $entry in
  machine) ;;
  traefik)
    wait_for 300 kubectl --namespace kube-system get deployment traefik
    kubectl --namespace kube-system rollout status deployment traefik --timeout=300s
    ;;
  ingress-nginx)
    helm pull ingress-nginx --repo https://kubernetes.github.io/ingress-nginx --version "$nginx_version" --destination "$downloads"
    check "$downloads/ingress-nginx-$nginx_version.tgz" "$nginx_sha256"
    # 流水线机器上的 AppArmor 不让 nginx 给自己的进程发信号（kill 回 13），它重新加载不了配置、一直起不来：这个 Pod 不套
    helm install ingress-nginx "$downloads/ingress-nginx-$nginx_version.tgz" --namespace ingress-nginx --create-namespace --wait --timeout 5m \
      --set controller.podSecurityContext.appArmorProfile.type=Unconfined
    ;;
  cilium)
    crds=$(fetch "https://github.com/kubernetes-sigs/gateway-api/releases/download/$gateway_api_version/standard-install.yaml" "$gateway_api_sha256")
    kubectl apply --server-side --filename "$crds"
    package=$(fetch "https://helm.cilium.io/cilium-$cilium_version.tgz" "$cilium_sha256")
    helm install cilium "$package" --namespace kube-system --wait --timeout 8m \
      --set kubeProxyReplacement=true --set k8sServiceHost="$node_ip" --set k8sServicePort=6443 \
      --set ipam.mode=kubernetes --set operator.replicas=1 --set gatewayAPI.enabled=true
    ;;
esac
kubectl wait node --all --for=condition=Ready --timeout=180s

install_shop() {
  step "应用"
  kubectl apply --filename "$here/manifests/shop.yaml" --filename "$here/manifests/middleware.yaml" --filename "$here/manifests/relay.yaml"
  wait_for 60 kubectl apply --filename "$here/manifests/entry-$entry.yaml"

  step "*.shop.test 在集群里解析到入口"
  case $entry in
    traefik) service=(--namespace kube-system traefik) ;;
    ingress-nginx) service=(--namespace ingress-nginx ingress-nginx-controller) ;;
    cilium) service=(--namespace shop cilium-gateway-shop) ;;
  esac
  wait_for 120 kubectl get service "${service[@]}"
  entry_ip=$(kubectl get service "${service[@]}" --output 'jsonpath={.spec.clusterIP}')
  kubectl apply --filename - <<YAML
apiVersion: v1
kind: ConfigMap
metadata: { name: coredns-custom, namespace: kube-system }
data:
  shop.server: |
    shop.test:53 {
      errors
      template IN A shop.test {
        answer "{{ .Name }} 30 IN A $entry_ip"
      }
      template IN AAAA shop.test {
        rcode NOERROR
      }
    }
YAML
  kubectl --namespace kube-system rollout restart deployment coredns
  kubectl --namespace kube-system rollout status deployment coredns --timeout=180s
  kubectl --namespace shop wait deployment --all --for=condition=Available --timeout=180s
  kubectl --namespace relay wait deployment --all --for=condition=Available --timeout=300s
}
[ "$entry" = machine ] || install_shop

# 有一种入口的主库放在集群外面、自己的 MySQL 里，照给装的人看的写法来：先建好库与只管这个库的账号，连接地址放进自己的 Secret
database=()
if [ "$entry" = ingress-nginx ]; then
  step "主库用的 MySQL"
  mysql=$(sed -n 's|^.*tools/realmysql/up.sh \(docker.io/library/mysql:.*\)$|\1|p' "$here/../../.github/workflows/test.yml") # 与只跑库的那一项同一个版本
  "$here/../realmysql/up.sh" "$mysql" "$node_ip"
  docker exec --interactive atlhyper-realmysql mysql -uroot -ptest-only-password <<'SQL'
CREATE DATABASE atlhyper;
CREATE USER 'atlhyper'@'%' IDENTIFIED BY 'test-only-password';
GRANT ALL ON atlhyper.* TO 'atlhyper'@'%';
SQL
  kubectl create namespace atlhyper
  kubectl --namespace atlhyper create secret generic atlhyper-database \
    --from-literal="MASTER_DB_DSN=atlhyper:test-only-password@tcp($node_ip:3306)/atlhyper"
  database=(--set master.database.type=mysql --set master.database.existingSecret=atlhyper-database)
fi

step "AtlHyper"
helm install atlhyper "$chart" --namespace atlhyper --create-namespace --wait --timeout 10m \
  --set clusterId="real-$entry" --set size=small \
  --set image.registry=example.test --set image.repository=atlhyper --set image.tag=ci "${database[@]}" \
  $([ "$entry" = machine ] || echo --set agent.containerLogs.namespaces='{shop}')
if [[ $1 == *-old ]]; then
  step "Station 换成以前的清单：官方采集器的镜像，配置先写成文件"
  official=$(sed -n 's|^ *image: \(.*opentelemetry-collector-contrib:.*\)$|\1|p' "$here/manifests/relay.yaml")
  kubectl --namespace atlhyper get statefulset atlhyper-station --output json | jq --arg official "$official" --from-file "$here/manifests/station-before.jq" | kubectl replace --filename -
  kubectl --namespace atlhyper rollout status statefulset atlhyper-station --timeout=10m
fi
kubectl get pod --all-namespaces --output wide
step "好了"
