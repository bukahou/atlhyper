#!/usr/bin/env bash
# 挑一份给 Mac 用的 Agent，放进主控的镜像。它只有在 Mac 上编得出来，而 GitHub 的 Mac 机器时常排不到，所以发布不等它：
# 门禁在一台 Mac 上真的装过、每一步都过了，才把编好的留下来（test.yml 的「install on macOS」，叫 mac-agent），这里挑一份现成的。
#
# 只认自己的流水线留下的：在本仓跑的（不是别人的副本来的），编它的提交已经在这次发布的代码里；下载来的与 GitHub 记着的校验和对得上；
# 程序自己写着的提交就是那一个，编的时候没有改动过。有一样对不上就不要那一份，看下一份。
#
# 有几份时，要「编它之后又改过 Agent 的提交」最少的；一样少的要最早的那一份：Agent 没有改过，带的就一直是同一份，Mac 上不会说有新的一版。
#
# 用法（仓的根目录下，要完整的历史）：pick-mac.sh <放到哪个目录>；要 GH_TOKEN 与 actions: read。
# 挑到了往 $GITHUB_OUTPUT 写 commit=（编它的提交）与 sha256=（压缩包的）；没有挑到不写，也不算出错：主控会说自己没有带。旧了、没有，都打一条提醒
set -euo pipefail
dir=$1
name=atlhyper-agent-darwin-arm64
# 改了这些，编出来的就不一样（tools/releaseplan 的测试核对没有少写）
paths=(go.mod go.sum common model_v3 atlhyper_agent atlhyper_agent_v2 atlhyper_station cmd/atlhyper_agent tools/agentrelease/build-mac.sh ':(exclude)*_test.go')
api="repos/$GITHUB_REPOSITORY/actions/artifacts"
refresh="编一份新的：gh workflow run test.yml --ref ${GITHUB_REF_NAME:-dev} -f real=mac-install，过了之后，下一次发布带上"
work=$(mktemp -d)
trap 'rm -rf "${work:?}"' EXIT

ask() { # 问三次：偶尔答不上来
  local try
  for try in 1 2 3; do
    if "$@"; then return 0; fi
    sleep $((try * ${WAIT_EVERY:-5}))
  done
  return 1
}

tell() { # notice 或 warning、标题、内容
  echo "::$1 title=$2::$3"
  echo "**$2** $3" >>"${GITHUB_STEP_SUMMARY:-/dev/null}"
}

if ! ask gh api --paginate "$api?name=mac-agent&per_page=100" --jq '.artifacts[] | select(.expired | not) | select(.workflow_run.head_repository_id == .workflow_run.repository_id) | [.id, .workflow_run.head_sha, .digest] | @tsv' >"$work/all"; then
  tell warning "这个主控没有带 Mac 用的程序" "问不到编好的有哪几份。下一次发布再看"
  exit 0
fi

# 每一份：之后又改过 Agent 的提交有几个、编它的提交是什么时候的
while read -r id commit digest; do
  if git merge-base --is-ancestor "$commit" HEAD 2>/dev/null; then
    echo "$(git rev-list --count "$commit..HEAD" -- "${paths[@]}") $(git show --no-patch --format=%ct "$commit") $id $commit $digest"
  fi
done <"$work/all" | sort -k1,1n -k2,2n -k3,3n >"$work/ours"

# take <编号> <提交> <校验和>：下载、核对；不对的不要
take() {
  ask gh api "$api/$1/zip" >"$work/mac-agent.zip" || return 1
  if [ "sha256:$(sha256sum <"$work/mac-agent.zip" | cut -d' ' -f1)" != "$3" ]; then echo "$1：与 GitHub 记着的校验和不一样"; return 1; fi
  rm -rf "$work/taken"
  unzip -q "$work/mac-agent.zip" "$name.gz" -d "$work/taken" || return 1
  gzip -dc "$work/taken/$name.gz" >"$work/taken/program" || return 1
  (cd "$work" && go version -m taken/program) >"$work/made" || return 1 # 不在仓里跑：go.mod 要的那一版 go 这里不一定有
  local want
  for want in GOOS=darwin GOARCH=arm64 "vcs.revision=$2" vcs.modified=false; do
    if ! grep -qw -- "$want" "$work/made"; then echo "$1：程序自己写着的不是 $want"; return 1; fi
  done
}

while read -r missing _ id commit digest; do
  take "$id" "$commit" "$digest" || continue
  version=$(sed -n 's/.*buildinfo\.version=\([^ "]*\).*/\1/p' "$work/made")
  mkdir -p "$dir"
  mv "$work/taken/$name.gz" "$dir/"
  {
    echo "commit=$commit"
    echo "sha256=$(sha256sum <"$dir/$name.gz" | cut -d' ' -f1)"
  } >>"$GITHUB_OUTPUT"
  if [ "$missing" = 0 ]; then
    tell notice "Mac 用的程序" "$version，之后 Agent 的代码没有改过"
  else
    tell warning "Mac 用的程序是旧的一版" "$version，之后 Agent 的代码又有 $missing 个提交，Mac 上还没有。$refresh"
  fi
  exit 0
done <"$work/ours"

tell warning "这个主控没有带 Mac 用的程序" "没有一份编好的在这次发布的代码里。$refresh"
