#!/bin/sh
set -eu

umask 077

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
PROJECT_DIR=$(CDPATH= cd -- "$SCRIPT_DIR/.." && pwd)
cd "$PROJECT_DIR"

CONFIG_FILE=${GROK2API_CONFIG:-$PROJECT_DIR/config.yaml}
CREDENTIALS_FILE=${GROK2API_CREDENTIALS_FILE:-$PROJECT_DIR/.initial-admin-credentials}
TEMPLATE_FILE=$PROJECT_DIR/config.example.yaml
NEW_INSTALL=0
ADMIN_USERNAME=admin
ADMIN_PASSWORD=

require_command() {
  if ! command -v "$1" >/dev/null 2>&1; then
    echo "缺少命令：$1" >&2
    exit 1
  fi
}

require_command docker
require_command openssl

if ! docker compose version >/dev/null 2>&1; then
  echo "未检测到 Docker Compose，请先安装 Docker Compose v2。" >&2
  exit 1
fi

if [ ! -f "$CONFIG_FILE" ]; then
  if [ ! -f "$TEMPLATE_FILE" ]; then
    echo "找不到配置模板：$TEMPLATE_FILE" >&2
    exit 1
  fi

  JWT_SECRET=$(openssl rand -hex 32)
  ENCRYPTION_KEY=$(openssl rand -base64 32 | tr -d '\r\n')
  ADMIN_PASSWORD=$(openssl rand -hex 16)
  TEMP_CONFIG=$(mktemp "${CONFIG_FILE}.tmp.XXXXXX")

  awk \
    -v jwt="$JWT_SECRET" \
    -v encryption="$ENCRYPTION_KEY" \
    -v password="$ADMIN_PASSWORD" \
    '{
      gsub(/replace-with-at-least-32-characters/, jwt)
      gsub(/replace-with-base64-key/, encryption)
      gsub(/replace-with-a-strong-password/, password)
      print
    }' "$TEMPLATE_FILE" > "$TEMP_CONFIG"

  mv "$TEMP_CONFIG" "$CONFIG_FILE"
  chmod 600 "$CONFIG_FILE"

  {
    echo "Grok2API Custom 首次部署管理员"
    echo "生成时间：$(date -u '+%Y-%m-%dT%H:%M:%SZ')"
    echo "用户名：$ADMIN_USERNAME"
    echo "密码：$ADMIN_PASSWORD"
    echo ""
    echo "首次登录后请立即修改密码，并删除本文件。"
  } > "$CREDENTIALS_FILE"
  chmod 600 "$CREDENTIALS_FILE"
  NEW_INSTALL=1
  echo "已生成安全配置和随机管理员密码。"
else
  echo "检测到已有配置，不会重新生成或重置管理员密码。"
fi

export GROK2API_CONFIG="$CONFIG_FILE"

if ! docker compose pull grok2api; then
  echo "远程镜像暂不可用，改为从当前源码构建。"
  docker compose build --pull grok2api
fi

docker compose up -d grok2api

CONTAINER_ID=$(docker compose ps -q grok2api)
if [ -z "$CONTAINER_ID" ]; then
  echo "容器未成功创建。" >&2
  docker compose logs --tail=100 grok2api >&2 || true
  exit 1
fi

ATTEMPT=0
STATUS=starting
while [ "$ATTEMPT" -lt 60 ]; do
  STATUS=$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$CONTAINER_ID" 2>/dev/null || echo missing)
  if [ "$STATUS" = healthy ] || [ "$STATUS" = running ]; then
    break
  fi
  if [ "$STATUS" = unhealthy ] || [ "$STATUS" = exited ] || [ "$STATUS" = dead ] || [ "$STATUS" = missing ]; then
    break
  fi
  ATTEMPT=$((ATTEMPT + 1))
  sleep 2
done

if [ "$STATUS" != healthy ] && [ "$STATUS" != running ]; then
  echo "服务启动失败，容器状态：$STATUS" >&2
  docker compose logs --tail=100 grok2api >&2 || true
  exit 1
fi

if [ "$NEW_INSTALL" -eq 1 ]; then
  TEMP_CONFIG=$(mktemp "${CONFIG_FILE}.tmp.XXXXXX")
  awk '
    /^bootstrapAdmin:/ { in_bootstrap = 1 }
    in_bootstrap && /^[^[:space:]#]/ && !/^bootstrapAdmin:/ { in_bootstrap = 0 }
    in_bootstrap && /^[[:space:]]+password:/ { sub(/password:.*/, "password: \"\"") }
    { print }
  ' "$CONFIG_FILE" > "$TEMP_CONFIG"
  mv "$TEMP_CONFIG" "$CONFIG_FILE"
  chmod 600 "$CONFIG_FILE"

  echo ""
  echo "部署成功。首次管理员信息："
  echo "  用户名：$ADMIN_USERNAME"
  echo "  密码：$ADMIN_PASSWORD"
  echo "  凭据文件：$CREDENTIALS_FILE"
  echo ""
  echo "首次登录后请立即修改密码，并删除凭据文件。"
else
  echo "部署/更新成功，现有管理员密码保持不变。"
fi

echo "访问地址：http://服务器IP:${GROK2API_PORT:-8000}"
