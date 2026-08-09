#!/bin/sh
set -eu

umask 077

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
PROJECT_DIR=$(CDPATH= cd -- "$SCRIPT_DIR/.." && pwd)

REPOSITORY_URL=${GROK2API_REPOSITORY_URL:-https://github.com/ambitionwula/grok2api-custom.git}
BRANCH=${GROK2API_BRANCH:-main}
SOURCE_DIR=${GROK2API_SOURCE_DIR:-$PROJECT_DIR}
DEPLOY_DIR=${GROK2API_DEPLOY_DIR:-/opt/grok2api}
STATE_DIR=${GROK2API_UPDATE_STATE_DIR:-/var/lib/grok2api-updater}
CONFIG_PATH=${GROK2API_CONFIG_PATH:-$DEPLOY_DIR/config.yaml}
DATA_TYPE=${GROK2API_DATA_TYPE:-}
DATA_SOURCE=${GROK2API_DATA_SOURCE:-}
DATA_VOLUME_NAME=${GROK2API_DATA_VOLUME_NAME:-grok2api-custom_grok2api-data}
PORT=${GROK2API_PORT:-8000}
TZ_VALUE=${TZ:-Asia/Shanghai}
IMAGE_REPOSITORY=${GROK2API_IMAGE_REPOSITORY:-grok2api}
APP_GID=${GROK2API_APP_GID:-10001}

COMPOSE_FILE=$DEPLOY_DIR/compose.yaml
RUNTIME_ENV=$DEPLOY_DIR/.managed.env
UPDATER_CONFIG=/etc/grok2api-updater.conf
UPDATER_SCRIPT=/usr/local/sbin/grok2api-web-update
PATH_UNIT=/etc/systemd/system/grok2api-web-update.path
SERVICE_UNIT=/etc/systemd/system/grok2api-web-update.service

require_command() {
  if ! command -v "$1" >/dev/null 2>&1; then
    echo "缺少命令：$1" >&2
    exit 1
  fi
}

if [ "$(id -u)" -ne 0 ]; then
  echo "请使用 root 运行：sudo ./scripts/install-web-updater.sh" >&2
  exit 1
fi

require_command docker
require_command git
require_command systemctl
require_command install

if ! docker compose version >/dev/null 2>&1; then
  echo "未检测到 Docker Compose v2。" >&2
  exit 1
fi
if [ ! -d "$SOURCE_DIR/.git" ]; then
  echo "源码目录不是 Git 仓库：$SOURCE_DIR" >&2
  exit 1
fi
if [ ! -f "$SOURCE_DIR/docker/managed-compose.yaml" ] || [ ! -f "$SOURCE_DIR/scripts/web-update.sh" ]; then
  echo "当前源码缺少网页更新器部署文件。" >&2
  exit 1
fi

CONTAINER_NAME=${GROK2API_CONTAINER_NAME:-}
if [ -z "$CONTAINER_NAME" ]; then
  for candidate in grok2api grok2api-custom; do
    if docker inspect "$candidate" >/dev/null 2>&1; then
      CONTAINER_NAME=$candidate
      break
    fi
  done
fi
CONTAINER_NAME=${CONTAINER_NAME:-grok2api-custom}

PROJECT_NAME=${GROK2API_PROJECT_NAME:-}
OLD_IMAGE=
OLD_REVISION=
if docker inspect "$CONTAINER_NAME" >/dev/null 2>&1; then
  OLD_IMAGE=$(docker inspect --format '{{.Config.Image}}' "$CONTAINER_NAME")
  OLD_REVISION=$(docker inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$CONTAINER_NAME" 2>/dev/null || true)
  detected_project=$(docker inspect --format '{{index .Config.Labels "com.docker.compose.project"}}' "$CONTAINER_NAME" 2>/dev/null || true)
  if [ -z "$PROJECT_NAME" ] && [ "$detected_project" != '<no value>' ]; then
    PROJECT_NAME=$detected_project
  fi

  if [ "$CONFIG_PATH" = "$DEPLOY_DIR/config.yaml" ]; then
    detected_config=$(docker inspect --format '{{range .Mounts}}{{if eq .Destination "/run/grok2api/config.yaml"}}{{.Source}}{{end}}{{end}}' "$CONTAINER_NAME")
    if [ -n "$detected_config" ]; then
      CONFIG_PATH=$detected_config
    fi
  fi

  if [ -z "$DATA_TYPE" ] || [ -z "$DATA_SOURCE" ]; then
    detected_data=$(docker inspect --format '{{range .Mounts}}{{if eq .Destination "/app/data"}}{{.Type}}|{{if eq .Type "volume"}}{{.Name}}{{else}}{{.Source}}{{end}}{{end}}{{end}}' "$CONTAINER_NAME")
    detected_type=${detected_data%%|*}
    detected_source=${detected_data#*|}
    if [ "$detected_type" = volume ]; then
      DATA_TYPE=volume
      DATA_SOURCE=grok2api-data
      DATA_VOLUME_NAME=$detected_source
    elif [ "$detected_type" = bind ]; then
      DATA_TYPE=bind
      DATA_SOURCE=$detected_source
    fi
  fi
fi
PROJECT_NAME=${PROJECT_NAME:-grok2api-custom}
DATA_TYPE=${DATA_TYPE:-volume}
DATA_SOURCE=${DATA_SOURCE:-grok2api-data}

if [ ! -f "$CONFIG_PATH" ]; then
  echo "找不到现有配置文件：$CONFIG_PATH" >&2
  echo "请先运行 ./scripts/deploy.sh 完成首次部署。" >&2
  exit 1
fi
if [ "$DATA_TYPE" = bind ]; then
  mkdir -p "$DATA_SOURCE"
fi

mkdir -p "$DEPLOY_DIR" "$STATE_DIR"
chown "root:$APP_GID" "$STATE_DIR"
chmod 0770 "$STATE_DIR"

if [ -f "$COMPOSE_FILE" ]; then
  backup_file="$COMPOSE_FILE.backup.$(date -u '+%Y%m%d%H%M%S')"
  cp "$COMPOSE_FILE" "$backup_file"
  echo "原部署文件已备份到：$backup_file"
fi
install -m 0644 "$SOURCE_DIR/docker/managed-compose.yaml" "$COMPOSE_FILE"
install -m 0755 "$SOURCE_DIR/scripts/web-update.sh" "$UPDATER_SCRIPT"

REVISION=$(git -C "$SOURCE_DIR" rev-parse HEAD)
SHORT_REVISION=$(printf '%s' "$REVISION" | cut -c1-12)
NEW_IMAGE="${IMAGE_REPOSITORY}:managed-${SHORT_REVISION}"

echo "正在构建当前 GitHub 版本镜像：$NEW_IMAGE"
docker build --pull --build-arg "VCS_REF=$REVISION" -t "$NEW_IMAGE" "$SOURCE_DIR"

runtime_temp=$(mktemp "$DEPLOY_DIR/.managed.env.XXXXXX")
{
  printf 'GROK2API_IMAGE=%s\n' "$NEW_IMAGE"
  printf 'GROK2API_CONTAINER_NAME=%s\n' "$CONTAINER_NAME"
  printf 'GROK2API_PORT=%s\n' "$PORT"
  printf 'GROK2API_CONFIG_PATH=%s\n' "$CONFIG_PATH"
  printf 'GROK2API_DATA_TYPE=%s\n' "$DATA_TYPE"
  printf 'GROK2API_DATA_SOURCE=%s\n' "$DATA_SOURCE"
  printf 'GROK2API_DATA_VOLUME_NAME=%s\n' "$DATA_VOLUME_NAME"
  printf 'GROK2API_UPDATE_STATE_DIR=%s\n' "$STATE_DIR"
  printf 'TZ=%s\n' "$TZ_VALUE"
} > "$runtime_temp"
chmod 0600 "$runtime_temp"
mv -f "$runtime_temp" "$RUNTIME_ENV"

config_temp=$(mktemp "$DEPLOY_DIR/.updater-config.XXXXXX")
{
  printf 'STATE_DIR=%s\n' "$STATE_DIR"
  printf 'SOURCE_DIR=%s\n' "$SOURCE_DIR"
  printf 'REPOSITORY_URL=%s\n' "$REPOSITORY_URL"
  printf 'BRANCH=%s\n' "$BRANCH"
  printf 'COMPOSE_FILE=%s\n' "$COMPOSE_FILE"
  printf 'RUNTIME_ENV=%s\n' "$RUNTIME_ENV"
  printf 'PROJECT_NAME=%s\n' "$PROJECT_NAME"
  printf 'CONTAINER_NAME=%s\n' "$CONTAINER_NAME"
  printf 'IMAGE_REPOSITORY=%s\n' "$IMAGE_REPOSITORY"
  printf 'APP_GID=%s\n' "$APP_GID"
} > "$config_temp"
install -m 0600 "$config_temp" "$UPDATER_CONFIG"
rm -f "$config_temp"

cat > "$SERVICE_UNIT" <<EOF
[Unit]
Description=Grok2API controlled web updater
After=docker.service network-online.target
Requires=docker.service
ConditionPathExists=$STATE_DIR/request

[Service]
Type=oneshot
User=root
EnvironmentFile=$UPDATER_CONFIG
ExecStart=$UPDATER_SCRIPT
TimeoutStartSec=30min
Nice=10
IOSchedulingClass=best-effort
IOSchedulingPriority=6
NoNewPrivileges=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
EOF

cat > "$PATH_UNIT" <<EOF
[Unit]
Description=Watch for Grok2API web update requests

[Path]
PathExists=$STATE_DIR/request
Unit=grok2api-web-update.service

[Install]
WantedBy=multi-user.target
EOF
chmod 0644 "$SERVICE_UNIT" "$PATH_UNIT"

compose() {
  docker compose --project-name "$PROJECT_NAME" --env-file "$RUNTIME_ENV" -f "$COMPOSE_FILE" "$@"
}

container_state() {
  docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$CONTAINER_NAME" 2>/dev/null || printf 'missing'
}

wait_for_health() {
  attempt=0
  while [ "$attempt" -lt 120 ]; do
    state=$(container_state)
    case "$state" in
      healthy|running) return 0 ;;
      unhealthy|exited|dead|missing) return 1 ;;
    esac
    attempt=$((attempt + 1))
    sleep 2
  done
  return 1
}

echo "正在切换到支持网页更新的新版本。"
if ! compose up -d --no-build --force-recreate grok2api || ! wait_for_health; then
  echo "新版本启动失败。" >&2
  if [ -n "$OLD_IMAGE" ]; then
    sed "s|^GROK2API_IMAGE=.*|GROK2API_IMAGE=$OLD_IMAGE|" "$RUNTIME_ENV" > "$RUNTIME_ENV.rollback"
    mv -f "$RUNTIME_ENV.rollback" "$RUNTIME_ENV"
    chmod 0600 "$RUNTIME_ENV"
    compose up -d --no-build --force-recreate grok2api || true
    wait_for_health || true
    echo "已尝试恢复原镜像：$OLD_IMAGE" >&2
  fi
  exit 1
fi

printf '%s\n' "$REVISION" > "$STATE_DIR/deployed-revision"
{
  printf 'state=idle\n'
  printf 'requestedAt=\n'
  printf 'startedAt=\n'
  printf 'completedAt=\n'
  printf 'currentRevision=%s\n' "$REVISION"
  printf 'targetRevision=\n'
  printf 'message=网页更新器已安装\n'
} > "$STATE_DIR/status"
chown "root:$APP_GID" "$STATE_DIR/deployed-revision" "$STATE_DIR/status"
chmod 0660 "$STATE_DIR/deployed-revision" "$STATE_DIR/status"
rm -f "$STATE_DIR/request"

systemctl daemon-reload
systemctl enable --now grok2api-web-update.path

echo ""
echo "网页更新器安装完成。"
echo "管理页面可以直接提交更新，服务器将从 $REPOSITORY_URL 的 $BRANCH 分支更新。"
echo "配置和数据位置保持不变："
echo "  配置：$CONFIG_PATH"
echo "  数据：$DATA_TYPE $DATA_SOURCE"
echo "  状态：$STATE_DIR"
