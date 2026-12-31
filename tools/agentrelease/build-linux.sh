#!/bin/sh
# 编一份 Linux 用的 Agent，压缩好放进一个目录：外面的机器从主控下载的、集群里每台节点上跑的，是同一份。
# 流水线在两种架构自己的机器上各编一次，主控与 Station 的镜像都用现成的（place-linux.sh）；本地构建镜像时没有现成的，在镜像里照样用它编。
# 这里只编，⛔ 不签名：发布说明与签名在构建主控镜像时写，签名用的私钥不到这里来
# 用法（仓的根目录下）：build-linux.sh <amd64|arm64> <哪一版> <提交> <那个提交的时刻，秒数> <放进哪个目录>
# 在流水线里跑时，往 $GITHUB_OUTPUT 写 <架构>=<压缩包的校验和>
set -eu
arch=$1 version=$2 commit=$3 built=$4 dir=$5
name=atlhyper-agent-linux-$arch
export CGO_ENABLED=0 GOOS=linux GOARCH="$arch"
mkdir -p "$dir"
# remove_all_sd：prometheus 接收器不带各家云的服务发现。Agent 只抓写死的地址，不带的话程序小一半
go build -tags remove_all_sd -ldflags="-s -w -X AtlHyper/common/buildinfo.version=$version -X AtlHyper/common/buildinfo.commit=$commit -X AtlHyper/common/buildinfo.built=$built" -o "$dir/$name" ./cmd/atlhyper_agent
if [ "$(go env GOHOSTOS)/$(go env GOHOSTARCH)" = "linux/$arch" ]; then # 另一种架构的在这台机器上跑不起来
  [ "$("$dir/$name" version)" = "$version" ]
fi
gzip -9 -f "$dir/$name"
ls -l "$dir"
if [ -n "${GITHUB_OUTPUT:-}" ]; then echo "$arch=$(sha256sum <"$dir/$name.gz" | cut -d' ' -f1)" >>"$GITHUB_OUTPUT"; fi
