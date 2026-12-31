#!/bin/sh
# 构建镜像时放好一份 Linux 用的 Agent（压缩的）。流水线交了编好的，核对过就用那一份：校验和对得上，程序自己写着的架构、提交、版本、时刻
# 就是这一次的，编的时候没有改动过。什么都没有交的（本地 docker build）当场编，用的是同一个脚本 build-linux.sh。
# 交了却对不上就停，⛔ 不改成自己编：说明交进来的不是这一次的。
# 用法（仓的根目录下）：place-linux.sh <amd64|arm64> <交进来的目录> <各份的校验和，如「amd64:… arm64:…」，空 = 没有交> <哪一版> <提交> <时刻> <放进哪个目录>
set -eu
arch=$1 given=$2 sums=$3 version=$4 commit=$5 built=$6 dir=$7
name=atlhyper-agent-linux-$arch
if [ -z "$sums" ] && [ ! -e "$given/$name.gz" ]; then
  exec "$(dirname "$0")/build-linux.sh" "$arch" "$version" "$commit" "$built" "$dir"
fi
work=$(mktemp -d)
trap 'rm -rf "${work:?}"' EXIT
echo "$(echo "$sums" | tr ' ' '\n' | sed -n "s/^$arch://p")  $given/$name.gz" | sha256sum -c -
gzip -dc "$given/$name.gz" >"$work/program"
go version -m "$work/program" >"$work/made"
need() { grep -qw -- "$1" "$work/made" || { echo "交进来的程序自己写着的不是 $1" >&2; exit 1; }; }
for want in GOOS=linux "GOARCH=$arch" CGO_ENABLED=0 -tags=remove_all_sd "vcs.revision=$commit" vcs.modified=false; do need "$want"; done
said() { sed -n "s/.*buildinfo\.$1=\([^ \"]*\).*/\1/p" "$work/made"; }
same() { [ "$(said "$1")" = "$2" ] || { echo "交进来的程序的 $1 是「$(said "$1")」，这一次的是「$2」" >&2; exit 1; }; }
same version "$version"
same commit "$commit"
same built "$built"
mkdir -p "$dir"
cp "$given/$name.gz" "$dir/"
