#!/usr/bin/env bash
# 给这次发布的两个镜像（Station、主控）再打上正式版本的标签（REGISTRIES 里的仓库都打）。两个都推完、都带着同一个标签之后才跑。
#
# 用法：tag_release.sh <正式版本号> <这次的标签>
# 环境变量：REGISTRIES（空格分开）、IMAGE_NAMESPACE
#
# 发过的正式版本不改：装的人今天和明天拿到的是同一个东西。
#   一处都没有这个版本            → 打上
#   已有的都就是这次的镜像        → 把缺的补上（重跑同一次）
#   每一处都有、是以前发的        → 不动（合进 main 但没换版本号，是平常的情形）
#   有的有、有的没有、又不是这次的 → 失败：以前那次只发了一半，换一个新的版本号
set -euo pipefail

version="${1:?用法：tag_release.sh <正式版本号> <这次的标签>}"
tag="${2:?用法：tag_release.sh <正式版本号> <这次的标签>}"
: "${REGISTRIES:?没有 REGISTRIES}" "${IMAGE_NAMESPACE:?没有 IMAGE_NAMESPACE}"

# digest_of <仓库> <镜像> <标签>：打印这个标签指向的内容；没有这个标签时打印空行；查不到（网络、权限、限流）时失败
digest_of() {
  local registry="$1" repo="$2" ref="$3" api token_url token headers status
  case "$registry" in
    docker.io) api="https://registry-1.docker.io"; token_url="https://auth.docker.io/token?service=registry.docker.io&scope=repository:${repo}:pull" ;;
    ghcr.io) api="https://ghcr.io"; token_url="https://ghcr.io/token?scope=repository:${repo}:pull" ;;
    *) echo "::error::不认得镜像仓库「${registry}」" >&2; return 1 ;;
  esac
  token=$(curl -fsS --retry 3 --max-time 30 "$token_url" | jq -er .token) || { echo "::error::拿不到 ${registry}/${repo} 的读取令牌" >&2; return 1; }
  headers=$(mktemp)
  status=$(curl -sS --retry 3 --max-time 30 --head -o "$headers" -w '%{http_code}' \
    -H "Authorization: Bearer ${token}" \
    -H "Accept: application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json" \
    "${api}/v2/${repo}/manifests/${ref}") || { rm -f "$headers"; echo "::error::查 ${registry}/${repo}:${ref} 失败" >&2; return 1; }
  local digest
  digest=$(tr -d '\r' <"$headers" | awk 'tolower($1) == "docker-content-digest:" { print $2 }')
  rm -f "$headers"
  case "$status" in
    200) [ -n "$digest" ] || { echo "::error::${registry}/${repo}:${ref} 的回应里没有内容摘要" >&2; return 1; }
      echo "$digest" ;;
    404) echo "" ;;
    *) echo "::error::查 ${registry}/${repo}:${ref} 得到 ${status}" >&2; return 1 ;;
  esac
}

missing=() same=() other=()
for registry in $REGISTRIES; do
  for service in station controller; do
    repo="${IMAGE_NAMESPACE}/atlhyper-${service}"
    image="${registry}/${repo}"
    current=$(digest_of "$registry" "$repo" "$tag")
    [ -n "$current" ] || { echo "::error::${image}:${tag} 不存在：两个镜像都推完才能打正式版本" >&2; exit 1; }
    released=$(digest_of "$registry" "$repo" "$version")
    if [ -z "$released" ]; then
      missing+=("$image")
    elif [ "$released" = "$current" ]; then
      same+=("$image")
    else
      other+=("$image")
    fi
  done
done

if [ "${#other[@]}" -gt 0 ]; then
  if [ "${#missing[@]}" -eq 0 ] && [ "${#same[@]}" -eq 0 ]; then
    echo "${version} 以前已经发过，不改它；要发新的正式版本，先换 Chart.yaml 的 appVersion"
    exit 0
  fi
  echo "::error::${version} 以前只发了一半（来自另一次构建的：${other[*]}）。换一个新的版本号再发" >&2
  exit 1
fi
if [ "${#missing[@]}" -eq 0 ]; then
  echo "${version} 已经是这次的镜像"
  exit 0
fi
for image in "${missing[@]}"; do
  docker buildx imagetools create -t "${image}:${version}" "${image}:${tag}"
  echo "已打上 ${image}:${version}"
done
