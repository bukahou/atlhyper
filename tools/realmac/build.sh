#!/bin/sh
# 在 Mac 上真的装一遍要的几样东西，都在 Mac 上编。
#   build.sh agent <目录>   生成这一次用的钥匙，编装上去的那一版：<目录>/mac-agent
#   build.sh rest <目录>    直接跑在这台上的主控 <目录>/master，与它先后带着的几套程序 <目录>/carried/：
#                             ci         装上去的那一版
#                             ci-newer   晚一分钟的一版
#                             ci-broken  晚两分钟、签过名、一起来就退出的一版（tools/realcluster/brokenagent）
#                             none       一份都没有带
# 钥匙只在这一个目录里，用完就没有了
set -eu
what=$1 dir=$2
name=atlhyper-agent-darwin-arm64
commit=$(git rev-parse HEAD)
built=$(git show --no-patch --format=%ct HEAD)

describe() { # 哪一版 哪一版的时刻：给 carried 里的那一套写上发布说明、签上名
  gzip -dc "$dir/carried/$1/$name.gz" >"$dir/program"
  "$dir/agentrelease" describe -version "$1" -built "$2" -os darwin -arch arm64 -key-file "$dir/agent-signing-key" "$dir/program" >"$dir/carried/$1/$name.release"
  grep -q '^signature=' "$dir/carried/$1/$name.release"
  rm "$dir/program"
}

case $what in
  agent)
    mkdir -p "$dir"
    go run ./tools/agentrelease new-key ci "$dir/agent-signing-key"
    tools/agentrelease/build-mac.sh ci "$commit" "$built" "$dir/mac-agent"
    ;;
  rest)
    go build -o "$dir/agentrelease" ./tools/agentrelease # 公钥已经在里面
    mkdir -p "$dir/carried/none" "$dir/carried/ci"
    cp "$dir/mac-agent/$name.gz" "$dir/carried/ci/"
    describe ci "$built"
    tools/agentrelease/build-mac.sh ci-newer "$commit" $((built + 60)) "$dir/carried/ci-newer"
    describe ci-newer $((built + 60))
    tools/agentrelease/build-mac.sh ci-broken "$commit" $((built + 120)) "$dir/carried/ci-broken" ./tools/realcluster/brokenagent
    describe ci-broken $((built + 120))
    go build -o "$dir/master" ./cmd/atlhyper_master_v2
    ;;
esac
