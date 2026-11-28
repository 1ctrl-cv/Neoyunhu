#!/usr/bin/env bash
# 把 CI 结果推送到云湖机器人（供 .github/workflows/ci-notify.yml 调用）。
# 用法: ci-notify.sh <success|failure> <sha> <ref> [ref_type]
set -euo pipefail

usage() {
  echo "用法: $0 <success|failure> <sha> <ref> [ref_type]" >&2
  exit 2
}

[ $# -ge 3 ] || usage

STATUS="$1"
COMMIT_SHA="$2"
REF_NAME="$3"
REF_TYPE="${4:-branch}"

case "$STATUS" in
  success|failure) ;;
  *) echo "未知状态: $STATUS" >&2; usage ;;
esac

API_BASE="${YHChat_API_BASE:-https://chat-go.jwzhd.com/open-apis/v1}"
TOKEN="${YHChat_BOT_TOKEN:-}"
RECV_ID="${YHChat_RECV_ID:-}"

# 没配置通知密钥时直接跳过：通知属于附加功能，不应让发布流程变红。
if [ -z "$TOKEN" ] || [ -z "$RECV_ID" ]; then
  echo "未配置 YHChat 通知密钥（YHChat_BOT_TOKEN / YHChat_RECV_ID），跳过通知" >&2
  exit 0
fi

RECV_TYPE="${YHChat_RECV_TYPE:-group}"
SUCCESS_CODE="${YHChat_SUCCESS_CODE:-1}"

case "$RECV_TYPE" in
  user|group) ;;
  *) echo "RECV_TYPE 必须是 user 或 group，当前: $RECV_TYPE" >&2; exit 1 ;;
esac

command -v curl >/dev/null || { echo "缺少 curl" >&2; exit 1; }
command -v jq   >/dev/null || { echo "缺少 jq"   >&2; exit 1; }
command -v git  >/dev/null || { echo "缺少 git"  >&2; exit 1; }

REPO="${GITHUB_REPOSITORY:-1ctrl-cv/yhchat-TUI}"
SHORT_SHA="${COMMIT_SHA:0:7}"
SERVER="${GITHUB_SERVER_URL:-https://github.com}"
RUN_ID="${GITHUB_RUN_ID:-0}"
ACTOR="${GITHUB_ACTOR:-unknown}"
VERSION="${VERSION:-$SHORT_SHA}"
BUILD_TIME=$(date -u '+%Y-%m-%d %H:%M:%S UTC')

RUN_URL="${SERVER%/}/${REPO}/actions/runs/${RUN_ID}"

VERSION_DISPLAY="${VERSION}"
if [[ "$VERSION" != *"$SHORT_SHA"* ]]; then
  VERSION_DISPLAY="${VERSION}-${SHORT_SHA}"
fi

# 最近提交（成功通知里用；非 tag 构建走默认分支逻辑）。
# 先初始化为空，避免 set -u 下未赋值变量导致脚本中断。
RAW_COMMITS=""

# ---------------- 成功与失败的模板区分 ----------------

if [ "$STATUS" = "failure" ]; then
  TITLE="构建失败"

  # 提取错误日志（读取 build_error.log 的最后 15 行）
  ERROR_MSG=""
  if [ -f "build_error.log" ] && [ -s "build_error.log" ]; then
    # 去掉 ANSI 颜色代码，只取最后 15 行，防止消息过长
    ERROR_MSG=$(sed -e 's/\x1b\[[0-9;]*m//g' build_error.log | tail -n 15)
  fi

  TEXT="## ${TITLE}

- **仓库**：${REPO}
- **分支**：${REF_NAME}
- **Commit**：${COMMIT_SHA}
- **版本**：${VERSION_DISPLAY}
- **触发者**：${ACTOR}
- **时间**：${BUILD_TIME}
"

  if [ -n "$ERROR_MSG" ]; then
    TEXT="${TEXT}
## 错误信息

\`\`\`text
${ERROR_MSG}
\`\`\`
"
  fi

  TEXT="${TEXT}
## 完整日志

[查看工作流日志](${RUN_URL})"

else
  # 成功逻辑
  if [ "$REF_TYPE" = "tag" ]; then
    TITLE="Release 构建完成"
    DOWNLOAD_URL="${SERVER%/}/${REPO}/releases/tag/${REF_NAME}"
    DOWNLOAD_TEXT="点击前往 Release 下载"

    # 获取上一个 Tag（寻找当前 Tag 的父节点最近的 Tag）
    PREV_TAG=$(git describe --tags --abbrev=0 "${REF_NAME}^" 2>/dev/null || true)

    if [ -n "$PREV_TAG" ]; then
      echo "发现上一个 Tag: $PREV_TAG，正在提取差异提交..."
      # 获取两个 Tag 之间的所有非合并提交
      RAW_COMMITS=$(git log "${PREV_TAG}..${REF_NAME}" --no-merges --pretty=format:"- %s (%an)" 2>/dev/null || true)
    else
      echo "未发现上一个 Tag（可能是初次发布），获取最近 20 条提交..."
      RAW_COMMITS=$(git log -n 20 --no-merges --pretty=format:"- %s (%an)" 2>/dev/null || true)
    fi
  else
    TITLE="Snapshot 构建完成"
    DOWNLOAD_URL="${RUN_URL}"
    DOWNLOAD_TEXT="点击下载构建产物"
    RAW_COMMITS=$(git log -n 20 --no-merges --pretty=format:"- %s (%an)" 2>/dev/null || true)
  fi

  # 处理提交记录为空的情况
  if [ -z "$RAW_COMMITS" ]; then
    RECENT_COMMITS="- 无提交记录"
  else
    # 限制最多显示 15 行，防止消息过长被云湖拒绝
    MAX_LINES=15
    COMMIT_COUNT=$(echo "$RAW_COMMITS" | grep -c '^-' || true)

    if [ "$COMMIT_COUNT" -gt "$MAX_LINES" ]; then
      RECENT_COMMITS=$(echo "$RAW_COMMITS" | head -n "$MAX_LINES")
      RECENT_COMMITS="${RECENT_COMMITS}
- ... 以及另外 $((COMMIT_COUNT - MAX_LINES)) 条提交"
    else
      RECENT_COMMITS="$RAW_COMMITS"
    fi
  fi

  TEXT="## ${TITLE}

- **版本**：${VERSION_DISPLAY}
- **触发者**：${ACTOR}
- **构建时间**：${BUILD_TIME}

## 最近提交

${RECENT_COMMITS}

## 下载

[${DOWNLOAD_TEXT}](${DOWNLOAD_URL})"
fi

# ---------------- 发送请求 ----------------

PAYLOAD=$(jq -n \
  --arg recvId "$RECV_ID" \
  --arg recvType "$RECV_TYPE" \
  --arg text "$TEXT" \
  '{recvId:$recvId, recvType:$recvType, contentType:"markdown", content:{text:$text}}')

RESP=$(curl -sS --max-time 30 --retry 3 --retry-delay 2 --fail-with-body \
  -X POST "${API_BASE%/}/bot/send?token=${TOKEN}" \
  -H 'Content-Type: application/json; charset=utf-8' \
  -d "$PAYLOAD")

echo "$RESP"
CODE=$(echo "$RESP" | jq -r '.code // empty' 2>/dev/null || true)
[ "$CODE" = "$SUCCESS_CODE" ] || { echo "云湖消息发送失败" >&2; exit 1; }
