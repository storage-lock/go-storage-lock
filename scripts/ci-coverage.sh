#!/usr/bin/env bash
# ci-coverage.sh —— 统计生态里每个仓的 CI 覆盖情况。可在本仓目录或工作区根目录执行。
#
# 用法：
#   bash scripts/ci-coverage.sh              打印统计与明细，末尾给 GO_WITHOUT_CI=N 等汇总行
#   bash scripts/ci-coverage.sh --quiet      只打印汇总行（脚本化用）
#
# 工作区定位：从本脚本所在目录向上找，取「至少有两个子目录含 go.mod」的那一层作为生态工作区；
# 找不到就退化为只统计本仓（此时数字只代表单仓，摘要里会注明）。
#
# 判定规则：
#   - Go 模块仓 = 目录里有 go.mod 且是 git 仓库；有 `.github/workflows/*.y*ml` 任一即算有 CI。
#   - 非 Go 仓 = 有 .git 但没有 go.mod（静态页面 / JVM / Python / skills 文档仓等）。
#   - docs / evidence / scripts 这类既非 git 也无 go.mod 的目录不计入仓数，仅在明细里标注。
#
# 退出码：0 = 全部 Go 模块仓都有 CI；1 = 存在无 CI 的 Go 模块仓（便于作为门禁）。
set -uo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

find_workspace() {
  local d="$HERE" depth=0
  while [ "$depth" -lt 3 ]; do
    d="$(cd "$d/.." && pwd)"
    local n=0
    local sub
    for sub in "$d"/*/; do
      [ -f "${sub}go.mod" ] && n=$((n + 1))
      [ "$n" -ge 2 ] && { echo "$d"; return 0; }
    done
    depth=$((depth + 1))
    [ "$d" = "/" ] && break
  done
  return 1
}

if ROOT="$(find_workspace)"; then
  SCOPE="workspace"
else
  ROOT="$(cd "$HERE/.." && pwd)"; SCOPE="single-repo"
fi

QUIET=0
[ "${1:-}" = "--quiet" ] && QUIET=1

GO_TOTAL=0
GO_WITH_CI=0
GO_WITHOUT_CI=0
NONGO_TOTAL=0
NO_GIT=0

GO_MISSING=()
NONGO_LIST=()
NO_GIT_LIST=()

REPOS=()
if [ "$SCOPE" = "single-repo" ]; then
  REPOS=("$ROOT")   # 单仓模式：本仓自己就是被统计的对象
else
  for d in "$ROOT"/*/; do REPOS+=("${d%/}"); done
fi

for d in "${REPOS[@]}"; do
  b="$(basename "$d")"
  has_workflow=0
  for f in "$d"/.github/workflows/*.y*ml; do
    [ -f "$f" ] && { has_workflow=1; break; }
  done
  if [ ! -d "$d/.git" ]; then
    NO_GIT=$((NO_GIT + 1)); NO_GIT_LIST+=("$b"); continue
  fi
  if [ -f "$d/go.mod" ]; then
    GO_TOTAL=$((GO_TOTAL + 1))
    if [ "$has_workflow" -eq 1 ]; then GO_WITH_CI=$((GO_WITH_CI + 1));
    else GO_WITHOUT_CI=$((GO_WITHOUT_CI + 1)); GO_MISSING+=("$b"); fi
  else
    NONGO_TOTAL=$((NONGO_TOTAL + 1))
    [ "$has_workflow" -eq 1 ] && NONGO_LIST+=("$b(有CI)") || NONGO_LIST+=("$b(无CI)")
  fi
done

if [ "$QUIET" -eq 0 ]; then
  echo "工作区：$ROOT（模式=$SCOPE）"
  echo "Go 模块仓：$GO_TOTAL（有 CI $GO_WITH_CI / 无 CI $GO_WITHOUT_CI）"
  echo "非 Go 仓：$NONGO_TOTAL（$(printf '%s ' "${NONGO_LIST[@]}")）"
  echo "非 git、非 Go 目录：$NO_GIT（$(printf '%s ' "${NO_GIT_LIST[@]}")）"
  if [ "$GO_WITHOUT_CI" -gt 0 ]; then
    echo "无 CI 的 Go 仓："
    printf '  - %s\n' "${GO_MISSING[@]}"
  fi
fi

echo "SCOPE=$SCOPE"
echo "GO_TOTAL=$GO_TOTAL"
echo "GO_WITH_CI=$GO_WITH_CI"
echo "GO_WITHOUT_CI=$GO_WITHOUT_CI"
echo "NONGO_TOTAL=$NONGO_TOTAL"
echo "NO_GIT_DIRS=$NO_GIT"

[ "$GO_WITHOUT_CI" -eq 0 ] && exit 0 || exit 1
