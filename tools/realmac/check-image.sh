#!/usr/bin/env bash
# 主控的镜像带没带上给 Mac 用的那一份：就是交进去的那一份，发布说明对得上、签过名；主控起得来，脚本里写着它的校验和，下载得到。
# 用法：check-image.sh <镜像> <交进去的那个目录>
set -euo pipefail
image=$1 given=$2 port=18080
work=$(mktemp -d)
trap 'docker rm --force check-image >/dev/null 2>&1 || true; rm -rf "${work:?}"' EXIT

docker run --rm --entrypoint tar "$image" -c -C machine-agent . | tar -x -C "$work"
ls -l "$work"
for platform in linux-amd64 linux-arm64 darwin-arm64; do
  name=atlhyper-agent-$platform
  grep -q '^signature=' "$work/$name.release"
  grep -qx 'version=ci' "$work/$name.release"
  grep -qx "os=${platform%-*}" "$work/$name.release"
  grep -qx "sha256=$(gzip -dc "$work/$name.gz" | sha256sum | cut -d' ' -f1)" "$work/$name.release"
done
name=atlhyper-agent-darwin-arm64.gz
cmp "$work/$name" "$given/$name"

placeholder=check-image-placeholder-not-a-real-secret
docker run --detach --name check-image --publish "127.0.0.1:$port:8080" --env MASTER_JWT_SECRET=$placeholder --env MASTER_ENCRYPTION_KEY=$placeholder \
  --env MASTER_ADMIN_USERNAME=admin --env MASTER_ADMIN_PASSWORD=$placeholder "$image" >/dev/null
for _ in $(seq 60); do curl -fsS -o "$work/install.sh" "http://127.0.0.1:$port/machines/install.sh" 2>/dev/null && break || sleep 1; done
[ -s "$work/install.sh" ] || { docker logs --tail 40 check-image; exit 1; }
grep -qx "AGENT_SHA256_arm64=$(sha256sum "$given/$name" | cut -d' ' -f1)" "$work/install.sh"
curl -fsS -o "$work/downloaded" "http://127.0.0.1:$port/machines/$name"
cmp "$work/downloaded" "$given/$name"
echo "镜像里有给 Mac 用的那一份，签过名，下载得到"
