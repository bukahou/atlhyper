#!/bin/sh
# 在 Mac 上真的装一遍要的几样东西，都在这台 Mac 上编：build.sh <目录>
#   <目录>/master           直接跑在这台上的主控
#   <目录>/carried/         它先后带着的几套程序
#     ci         装上去的那一版
#     ci-newer   晚一分钟的一版
#     ci-broken  晚两分钟、签过名、一起来就退出的一版（tools/realcluster/brokenagent）
#     none       一份都没有带
# 签名用的钥匙当场生成，公钥编进这几份程序；私钥只在这一个目录里，用完就没有了
set -eu
dir=$1
name=atlhyper-agent-darwin-arm64
commit=$(git rev-parse HEAD)
built=$(git show --no-patch --format=%ct HEAD)

mkdir -p "$dir/carried/none"
go run ./tools/agentrelease new-key ci "$dir/agent-signing-key"
go build -o "$dir/agentrelease" ./tools/agentrelease # 公钥已经在里面

carry() { # 哪一版 晚几秒 哪个程序
  at=$((built + $2))
  tools/agentrelease/build-mac.sh "$1" "$commit" "$at" "$dir/carried/$1" "$3"
  gzip -dc "$dir/carried/$1/$name.gz" >"$dir/program"
  "$dir/agentrelease" describe -version "$1" -built "$at" -os darwin -arch arm64 -key-file "$dir/agent-signing-key" "$dir/program" >"$dir/carried/$1/$name.release"
  grep -q '^signature=' "$dir/carried/$1/$name.release"
  rm "$dir/program"
  # 安装脚本的说明：版本是主控自己报的那个（下面编主控时写进去）
  "$dir/agentrelease" script -version ci -built "$at" -templates atlhyper_master_v2/machines -key-file "$dir/agent-signing-key" "$dir/carried/$1" >"$dir/install.sh.release"
  grep -q '^signature=' "$dir/install.sh.release"
  mv "$dir/install.sh.release" "$dir/carried/$1/"
}
carry ci 0 ./cmd/atlhyper_agent
carry ci-newer 60 ./cmd/atlhyper_agent
carry ci-broken 120 ./tools/realcluster/brokenagent
go build -ldflags "-X AtlHyper/common/buildinfo.version=ci" -o "$dir/master" ./cmd/atlhyper_master_v2
