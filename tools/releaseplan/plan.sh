#!/usr/bin/env bash
# 决定这次构建哪些组件、打什么标签、写 config 仓的哪个环境。release.yml 的 plan 用它，结果是 GITHUB_OUTPUT 的「键=值」。
#
# 用法：plan.sh <Chart.yaml>
# 环境变量：REF（refs/heads/…）；AGENT、CONTROLLER、WEB（true / false：和上一次构建成功比，改没改到这个组件）
#
# main 三个组件都构建：一次发布里三个镜像同一个标签，装的人只填一个版本。别的分支只构建改到的。
# 正式版本号只写一处：Chart.yaml 的 appVersion（安装包默认用的镜像标签）。空 = 还没定，不打正式版本的标签。
set -euo pipefail

chart="${1:?用法：plan.sh <Chart.yaml>}"
: "${REF:?没有 REF}" "${AGENT:?没有 AGENT}" "${CONTROLLER:?没有 CONTROLLER}" "${WEB:?没有 WEB}"

line=$(grep -E '^appVersion:' "$chart") || { echo "::error::${chart} 里没有 appVersion" >&2; exit 1; }
version=$(sed -E 's/^appVersion:[[:space:]]*//; s/[[:space:]]+$//; s/^"(.*)"$/\1/' <<<"$line")
if [ -n "$version" ] && ! [[ "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "::error::${chart} 的 appVersion「${version}」不是 v1.2.3 这种写法" >&2
  exit 1
fi

services=()
if [ "$REF" = "refs/heads/main" ]; then
  services=('"agent"' '"controller"' '"web"')
  echo "env_dir=prod"
  echo "tag_prefix=${version:-v1.0.0}"
  echo "release_version=${version}"
else
  [ "$AGENT" = "true" ] && services+=('"agent"')
  [ "$CONTROLLER" = "true" ] && services+=('"controller"')
  [ "$WEB" = "true" ] && services+=('"web"')
  echo "env_dir=dev"
  echo "tag_prefix=dev"
  echo "release_version="
fi
printf 'services=[%s]\n' "$(IFS=,; echo "${services[*]-}")"
