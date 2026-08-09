#!/bin/sh
set -eu

umask 007

STATE_DIR=${STATE_DIR:-/var/lib/grok2api-updater}
SOURCE_DIR=${SOURCE_DIR:-/opt/grok2api-source}
REPOSITORY_URL=${REPOSITORY_URL:-https://github.com/ambitionwula/grok2api-custom.git}
BRANCH=${BRANCH:-main}
COMPOSE_FILE=${COMPOSE_FILE:-/opt/grok2api/compose.yaml}
RUNTIME_ENV=${RUNTIME_ENV:-/opt/grok2api/.managed.env}
PROJECT_NAME=${PROJECT_NAME:-grok2api}
CONTAINER_NAME=${CONTAINER_NAME:-grok2api}
IMAGE_REPOSITORY=${IMAGE_REPOSITORY:-grok2api}
APP_GID=${APP_GID:-10001}

REQUEST_FILE=$STATE_DIR/request
STATUS_FILE=$STATE_DIR/status
REVISION_FILE=$STATE_DIR/deployed-revision
LOCK_FILE=$STATE_DIR/update.lock

REQUESTED_AT=
STARTED_AT=
CURRENT_REVISION=
TARGET_REVISION=
STEP=准备更新
COMPLETED=0

now() {
  date -u '+%Y-%m-%dT%H:%M:%SZ'
}

require_command() {
  if ! command -v "$1" >/dev/null 2>&1; then
    echo "缺少命令：$1" >&2
    return 1
  fi
}

status_value() {
  if [ ! -f "$STATUS_FILE" ]; then
    return 0
  fi
  sed -n "s/^$1=//p" "$STATUS_FILE" | sed -n '1p'
}

single_line() {
  printf '%s' "$1" | tr '\r\n' '  ' | cut -c1-512
}

write_status() {
  status_state=$1
  status_requested_at=$2
  status_started_at=$3
  status_completed_at=$4
  status_current_revision=$5
  status_target_revision=$6
  status_message=$(single_line "$7")
  status_temp=$(mktemp "$STATE_DIR/.status.XXXXXX")
  {
    printf 'state=%s\n' "$status_state"
    printf 'requestedAt=%s\n' "$status_requested_at"
    printf 'startedAt=%s\n' "$status_started_at"
    printf 'completedAt=%s\n' "$status_completed_at"
    printf 'currentRevision=%s\n' "$status_current_revision"
    printf 'targetRevision=%s\n' "$status_target_revision"
    printf 'message=%s\n' "$status_message"
  } > "$status_temp"
  chmod 0660 "$status_temp"
  chown "root:$APP_GID" "$status_temp"
  mv -f "$status_temp" "$STATUS_FILE"
}

on_exit() {
  exit_code=$?
  trap - EXIT HUP INT TERM
  set +e
  if [ "$exit_code" -ne 0 ] && [ "$COMPLETED" -eq 0 ]; then
    write_status failed "$REQUESTED_AT" "$STARTED_AT" "$(now)" "$CURRENT_REVISION" "$TARGET_REVISION" "更新失败：$STEP"
  fi
  rm -f "$REQUEST_FILE"
  exit "$exit_code"
}

compose() {
  docker compose --project-name "$PROJECT_NAME" --env-file "$RUNTIME_ENV" -f "$COMPOSE_FILE" "$@"
}

container_state() {
  docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$CONTAINER_NAME" 2>/dev/null || printf 'missing'
}

wait_for_health() {
  health_attempt=0
  while [ "$health_attempt" -lt 120 ]; do
    health_state=$(container_state)
    case "$health_state" in
      healthy|running)
        return 0
        ;;
      unhealthy|exited|dead|missing)
        return 1
        ;;
    esac
    health_attempt=$((health_attempt + 1))
    sleep 2
  done
  return 1
}

set_runtime_image() {
  runtime_image=$1
  runtime_temp=$(mktemp "${RUNTIME_ENV}.XXXXXX")
  awk -v image="$runtime_image" '
    BEGIN { replaced = 0 }
    /^GROK2API_IMAGE=/ { print "GROK2API_IMAGE=" image; replaced = 1; next }
    { print }
    END { if (!replaced) print "GROK2API_IMAGE=" image }
  ' "$RUNTIME_ENV" > "$runtime_temp"
  chmod 0600 "$runtime_temp"
  mv -f "$runtime_temp" "$RUNTIME_ENV"
}

rollback() {
  STEP=新版本启动失败，正在回滚旧镜像
  echo "$STEP" >&2
  cp "$STATE_DIR/runtime-env.previous" "$RUNTIME_ENV"
  chmod 0600 "$RUNTIME_ENV"
  if ! compose up -d --no-build --force-recreate grok2api; then
    STEP=新版本启动失败，并且旧镜像恢复失败
    return 1
  fi
  if ! wait_for_health; then
    STEP=新版本启动失败，并且旧镜像健康检查未通过
    return 1
  fi
  STEP=新版本启动失败，已自动恢复旧镜像
  return 0
}

if [ ! -f "$REQUEST_FILE" ]; then
  exit 0
fi

require_command flock
mkdir -p "$STATE_DIR"
exec 9>"$LOCK_FILE"
if ! flock -n 9; then
  echo "已有更新任务正在运行。" >&2
  exit 0
fi

trap on_exit EXIT
trap 'exit 1' HUP INT TERM

require_command git
require_command docker
require_command awk
require_command sed

if ! docker compose version >/dev/null 2>&1; then
  STEP=未检测到 Docker Compose v2
  exit 1
fi
if [ ! -f "$COMPOSE_FILE" ]; then
  STEP=找不到托管部署文件
  exit 1
fi
if [ ! -f "$RUNTIME_ENV" ]; then
  STEP=找不到托管部署环境文件
  exit 1
fi

REQUESTED_AT=$(status_value requestedAt)
if [ -z "$REQUESTED_AT" ]; then
  REQUESTED_AT=$(now)
fi
STARTED_AT=$(now)
if [ -f "$REVISION_FILE" ]; then
  CURRENT_REVISION=$(sed -n '1p' "$REVISION_FILE")
fi
if [ -z "$CURRENT_REVISION" ]; then
  CURRENT_REVISION=$(docker inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$CONTAINER_NAME" 2>/dev/null || true)
fi
if [ "$CURRENT_REVISION" = '<no value>' ]; then
  CURRENT_REVISION=
fi
write_status running "$REQUESTED_AT" "$STARTED_AT" "" "$CURRENT_REVISION" "" "正在获取 GitHub 最新版本"

STEP=准备托管源码目录
if [ ! -d "$SOURCE_DIR/.git" ]; then
  if [ -e "$SOURCE_DIR" ] && [ "$(find "$SOURCE_DIR" -mindepth 1 -maxdepth 1 -print -quit 2>/dev/null)" ]; then
    STEP=源码目录已存在但不是 Git 仓库
    exit 1
  fi
  mkdir -p "$(dirname "$SOURCE_DIR")"
  git clone --branch "$BRANCH" --single-branch "$REPOSITORY_URL" "$SOURCE_DIR"
fi

STEP=校验托管源码仓库
origin_url=$(git -C "$SOURCE_DIR" remote get-url origin)
if [ "$origin_url" != "$REPOSITORY_URL" ]; then
  STEP=托管源码仓库地址与更新器配置不一致
  exit 1
fi
if [ -n "$(git -C "$SOURCE_DIR" status --porcelain)" ]; then
  STEP=托管源码目录存在未提交修改
  exit 1
fi

STEP=拉取GitHub更新
git -C "$SOURCE_DIR" fetch --prune origin "$BRANCH"
if ! git -C "$SOURCE_DIR" show-ref --verify --quiet "refs/heads/$BRANCH"; then
  git -C "$SOURCE_DIR" checkout -b "$BRANCH" "origin/$BRANCH"
else
  git -C "$SOURCE_DIR" checkout "$BRANCH"
fi
git -C "$SOURCE_DIR" merge --ff-only "origin/$BRANCH"
TARGET_REVISION=$(git -C "$SOURCE_DIR" rev-parse HEAD)
write_status running "$REQUESTED_AT" "$STARTED_AT" "" "$CURRENT_REVISION" "$TARGET_REVISION" "正在构建新版本镜像"

if [ "$TARGET_REVISION" = "$CURRENT_REVISION" ] && wait_for_health; then
  COMPLETED=1
  write_status succeeded "$REQUESTED_AT" "$STARTED_AT" "$(now)" "$CURRENT_REVISION" "$TARGET_REVISION" "当前已经是 GitHub 最新版本"
  exit 0
fi

STEP=构建新版本镜像
short_revision=$(printf '%s' "$TARGET_REVISION" | cut -c1-12)
new_image="${IMAGE_REPOSITORY}:managed-${short_revision}"
docker build --pull --build-arg "VCS_REF=$TARGET_REVISION" -t "$new_image" "$SOURCE_DIR"

STEP=切换到新版本镜像
cp "$RUNTIME_ENV" "$STATE_DIR/runtime-env.previous"
chmod 0600 "$STATE_DIR/runtime-env.previous"
set_runtime_image "$new_image"
if ! compose up -d --no-build --force-recreate grok2api; then
  rollback || true
  exit 1
fi

STEP=等待新版本健康检查
if ! wait_for_health; then
  rollback || true
  exit 1
fi

revision_temp=$(mktemp "$STATE_DIR/.revision.XXXXXX")
printf '%s\n' "$TARGET_REVISION" > "$revision_temp"
chmod 0660 "$revision_temp"
chown "root:$APP_GID" "$revision_temp"
mv -f "$revision_temp" "$REVISION_FILE"
CURRENT_REVISION=$TARGET_REVISION
COMPLETED=1
write_status succeeded "$REQUESTED_AT" "$STARTED_AT" "$(now)" "$CURRENT_REVISION" "$TARGET_REVISION" "更新完成，新版本已通过健康检查"
echo "Grok2API 已更新到 $TARGET_REVISION"
