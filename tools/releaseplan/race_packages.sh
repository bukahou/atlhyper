#!/usr/bin/env bash
# 带竞态检测的 Go 测试分几份同时跑，列出一份里的包。用法：race_packages.sh <master|storage|aiops|rest>
# 前三份各是最慢的一块，没点名的都在 rest：新加的包不会漏（workflow_test.go 核对各份合起来正好是全部的包）
set -euo pipefail
root=AtlHyper/atlhyper_master_v2
master="^${root}\$"
storage="^${root}/(database|actions)(/|\$)"
aiops="^${root}/(aiops|alertcond|hourstats)(/|\$)"
case ${1:-} in
  master | storage | aiops) go list ./... | grep -E "${!1}" ;;
  rest) go list ./... | grep -vE "${master}|${storage}|${aiops}" ;;
  *) echo "没有这一份：${1:-}" >&2; exit 1 ;;
esac
