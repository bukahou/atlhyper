#!/usr/bin/env bash
# 要 Mac 的几个任务，有没有排到机器。GitHub 的 Mac 机器不够用时，排一刻钟没有人接的任务直接算取消：一步都没有跑，不是哪条测试没过。
# 用法：mac_queue.sh <任务的名字>…；要 GH_TOKEN 与 actions: read
set -euo pipefail
jobs=$(gh api --paginate "repos/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID/attempts/$GITHUB_RUN_ATTEMPT/jobs?per_page=100" \
  --jq '.jobs[] | select(.conclusion == "cancelled" and .runner_id == 0) | .name')
waited=()
for name in "$@"; do
  # 这份流水线被别的流水线调用时，任务的名字前面带着调用方的
  if grep -qE "(^|/ )$name\$" <<<"$jobs"; then waited+=("$name"); fi
done
if [ "${#waited[@]}" -gt 0 ]; then
  echo "::error title=没有排到 Mac 机器::${waited[*]}：一步都没有跑，不是测试没过。过一会儿再试：gh run rerun $GITHUB_RUN_ID --failed"
  exit 1
fi
echo "都排到了 Mac 机器；没有过的，看那个任务自己的日志"
