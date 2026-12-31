#!/bin/sh
# 编外面的 Mac 用的程序，压缩好放进一个目录。读 Mac 要系统库，只有在 Mac 上编得出来；这里只编，⛔ 不签名：
# 发布说明与签名都在构建主控镜像时写（deploy/docker/Dockerfile.controller），签名用的私钥不到这台机器上来
# 用法（仓的根目录下）：build-mac.sh <哪一版> <提交> <那个提交的时刻，秒数> <放进哪个目录> [哪个程序，默认 ./cmd/atlhyper_agent]
set -eu
version=$1 commit=$2 built=$3 dir=$4 program=${5:-./cmd/atlhyper_agent}
name=atlhyper-agent-darwin-arm64

export CGO_ENABLED=1 GOOS=darwin GOARCH=arm64
export MACOSX_DEPLOYMENT_TARGET=13.0 # 在哪一版以上的 macOS 上跑得起来；安装脚本也按它拦（atlhyper_master_v2/machines/install-mac.sh）
mkdir -p "$dir"
go build -tags remove_all_sd -ldflags="-s -w -X AtlHyper/common/buildinfo.version=$version -X AtlHyper/common/buildinfo.commit=$commit -X AtlHyper/common/buildinfo.built=$built" -o "$dir/$name" "$program"

file "$dir/$name" | grep -q 'executable arm64'
[ "$("$dir/$name" version)" = "$version" ]
codesign --verify --strict "$dir/$name" # 没有签名的在 Apple 芯片上跑不起来：链接时自动签的那一种就够
if [ "$program" = ./cmd/atlhyper_agent ]; then
  otool -l "$dir/$name" | grep -q "minos $MACOSX_DEPLOYMENT_TARGET\$"
  # 只用系统自带的库：别人的 Mac 上没有这台装的那些
  if otool -L "$dir/$name" | tail -n +2 | grep -v -e '^[[:space:]]*/usr/lib/' -e '^[[:space:]]*/System/Library/'; then
    echo "上面这几个库不是系统自带的" >&2
    exit 1
  fi
fi
gzip -9 -f "$dir/$name"
ls -l "$dir"
