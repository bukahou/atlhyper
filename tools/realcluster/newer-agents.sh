#!/usr/bin/env bash
# 真机测试「从网页更新」用的两个主控：都是刚构建好的那一个，只换掉它带着的 Agent。
#   ci-newer   晚一分钟的一版
#   ci-broken  晚两分钟、签过名、一起来就退出的一版（tools/realcluster/brokenagent）
# 用法：newer-agents.sh <放镜像与钥匙的目录> <刚构建好的那一版的时刻>
set -euo pipefail
dir=$1 built=$2
work=$(mktemp -d)
trap 'rm -rf "${work:?}"' EXIT

docker load --quiet --input "$dir/atlhyper-controller.tar"
# 安装脚本里写着几种程序的校验和，换了其中一个就要重新签：另外几种从原来的镜像里拿
docker run --rm --entrypoint tar example.test/atlhyper-controller:ci -c -C machine-agent . >"$work/carried.tar"
carry() { # 标签 晚几秒 哪个程序
  local tag=$1 at=$((built + $2)) name=atlhyper-agent-linux-amd64
  mkdir "$work/$tag"
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags remove_all_sd -ldflags "-s -w -X AtlHyper/common/buildinfo.version=$tag -X AtlHyper/common/buildinfo.built=$at" -o "$work/$tag/$name" "$3"
  go run ./tools/agentrelease describe -version "$tag" -built "$at" -arch amd64 -key-file "$dir/agent-signing-key" "$work/$tag/$name" >"$work/$tag/$name.release"
  grep -q '^signature=' "$work/$tag/$name.release"
  gzip -1 "$work/$tag/$name"
  mkdir "$work/$tag/all"
  tar -x -C "$work/$tag/all" -f "$work/carried.tar"
  cp "$work/$tag/$name".* "$work/$tag/all/"
  # 主控的版本没有变，还是 ci：它照自己的版本拼
  go run ./tools/agentrelease script -version ci -built "$at" -templates atlhyper_master_v2/machines -key-file "$dir/agent-signing-key" "$work/$tag/all" >"$work/$tag/install.sh.release"
  grep -q '^signature=' "$work/$tag/install.sh.release"
  rm -rf "${work:?}/$tag/all"
  printf 'FROM example.test/atlhyper-controller:ci\nCOPY %s.* install.sh.release machine-agent/\n' "$name" >"$work/$tag/Dockerfile"
  docker build --quiet --tag "example.test/atlhyper-controller:$tag" "$work/$tag"
}
carry ci-newer 60 ./cmd/atlhyper_agent
carry ci-broken 120 ./tools/realcluster/brokenagent
docker save --output "$dir/atlhyper-controller-newer.tar" example.test/atlhyper-controller:ci-newer example.test/atlhyper-controller:ci-broken
