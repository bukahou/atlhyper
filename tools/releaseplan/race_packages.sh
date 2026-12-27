#!/usr/bin/env bash
# Go 测试按包分几份同时跑，列出这几份里的包。用法：race_packages.sh <master|storage|aiops|rest>…
# 前三份各是最慢的一块，没点名的都在 rest：新加的包不会漏（releaseplan_test.go 核对各份合起来正好是全部的包）
set -euo pipefail
root=AtlHyper/atlhyper_master_v2
master="^${root}\$"
storage="^${root}/(database|actions)(/|\$)"
aiops="^${root}/(aiops|alertcond|hourstats)(/|\$)"
[ $# -gt 0 ] || { echo "没写哪一份" >&2; exit 1; }
for part in "$@"; do
  case ${part} in
    master | storage | aiops) go list ./... | grep -E "${!part}" ;;
    rest) go list ./... | grep -vE "${master}|${storage}|${aiops}" ;;
    *) echo "没有这一份：${part}" >&2; exit 1 ;;
  esac
done
