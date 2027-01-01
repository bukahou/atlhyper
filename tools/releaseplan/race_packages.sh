#!/usr/bin/env bash
# Go 测试按包分几份同时跑，列出这几份里的包。用法：race_packages.sh <master|storage|aiops|agent|gateway|rest>…
# 前几份各是最慢的一块，没点名的都在 rest：新加的包不会漏（gate_test.go 核对各份合起来正好是全部的包，一个不多、一个不少）
set -euo pipefail
root=AtlHyper/atlhyper_master
declare -A named=(
  [master]="^${root}(/scenarios|/wiring)?\$"
  [storage]="^${root}/(store/database|store/recurjournal|resolve/actions)(/|\$)"
  [aiops]="^${root}/(shared/aiops|shared/severity|shared/subject|detect/aiops|investigate/investigation|investigate/nextstep|detect/alertcond|intake/hourstats)(/|\$)"
  [agent]="^AtlHyper/atlhyper_(agent|station)(/|\$)"
  [gateway]="^${root}/(api/gateway|shared/clientip|auth|shared/opaquetoken|commands/account)(/|\$)"
)
[ $# -gt 0 ] || { echo "没写哪一份" >&2; exit 1; }
for part in "$@"; do
  if [ "${part}" = rest ]; then
    go list ./... | grep -vE "$(IFS='|'; echo "${named[*]}")"
  elif [ -n "${named[${part}]:-}" ]; then
    go list ./... | grep -E "${named[${part}]}"
  else
    echo "没有这一份：${part}" >&2
    exit 1
  fi
done
