#!/usr/bin/env bash
# release-check.sh（仓内薄包装）—— 真正的脚本在生态工作区根目录：<workspace>/scripts/release-check.sh
#
# 为什么放在这里：本仓是工作区里的一等仓，CI / 审查要能在 `cd go-storage-lock` 之后
# 直接跑 `bash scripts/release-check.sh --list-only` 看到生态发布视图。真正的检查逻辑
# 必须能看到全部兄弟仓，所以只有工作区布局下才有意义：
#
#   <workspace>/
#     go-storage-lock/          <- 本仓
#     scripts/release-check.sh  <- 真脚本
#
# 单独 clone 本仓（没有兄弟仓）时无法做跨仓检查，包装会打印说明并以 0 退出，
# 不假装「检查通过」。发布自检请到工作区根目录执行。
set -uo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
WS="$(cd "$HERE/../.." && pwd)"
REAL="$WS/scripts/release-check.sh"

if [ -x "$REAL" ]; then
  exec bash "$REAL" "$@"
fi

echo "release-check：未找到工作区级脚本 $REAL" >&2
echo "本包装只在生态工作区布局下可用（需要兄弟仓参与跨仓依赖检查）。" >&2
echo "单独 clone 本仓时请改用 'go build ./... && go test ./...' 自检；" >&2
echo "发布自检请到工作区根目录执行 bash scripts/release-check.sh --list-only。" >&2
exit 1
