#!/usr/bin/env bash
# 等同一次运行里另一个任务交出来的东西，拿到一个目录里。两个任务同时开始，做到要用它的那一步才等；那个任务没有成，这里当场失败。
# 用法：wait_artifact.sh <交出来的东西叫什么> <那个任务叫什么> <放到哪个目录>；要 GH_TOKEN，与 actions: read
set -euo pipefail
artifact=$1 job=$2 dir=$3
every=${WAIT_EVERY:-15} most=${WAIT_MOST:-2700}
jobs="repos/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID/attempts/$GITHUB_RUN_ATTEMPT/jobs?per_page=100"
SECONDS=0
until gh run download "$GITHUB_RUN_ID" --repo "$GITHUB_REPOSITORY" --name "$artifact" --dir "$dir" 2>/dev/null; do
  # 这份流水线被别的流水线调用时，任务的名字前面带着调用方的
  ended=$(gh api --paginate "$jobs" --jq ".jobs[] | select(.name | endswith(\"$job\")) | .conclusion // empty" || true)
  if [ -n "$ended" ] && [ "$ended" != success ]; then
    echo "::error::「$job」没有成（$ended），拿不到 $artifact"
    exit 1
  fi
  if [ "$SECONDS" -ge "$most" ]; then
    echo "::error::等了 $SECONDS 秒，「$job」还没有交出 $artifact"
    exit 1
  fi
  sleep "$every"
done
echo "等了 $SECONDS 秒，拿到 $artifact："
ls -l "$dir"
