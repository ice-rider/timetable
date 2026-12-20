#!/usr/bin/env bash
# First local boot of a dedicated pilot stack. Never imports or resets data.
set -euo pipefail
umask 077
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
cd -- "$root"
mode=${1:-start}
case "$mode" in
  start|--prepare|--mcp) ;;
  *) printf 'Использование: bash scripts/start-local.sh [--prepare|--mcp]\n' >&2; exit 2 ;;
esac
[[ $# -le 1 ]] || { echo 'Слишком много аргументов.' >&2; exit 2; }
cfg=deploy/.env.pilot
if [[ -L $cfg ]]; then echo "Символическая ссылка вместо $cfg: запуск отменён." >&2; exit 1; fi
if [[ ! -e $cfg ]]; then
  command -v openssl >/dev/null || { echo 'Для генерации паролей нужен openssl.' >&2; exit 1; }
  tmp=$(mktemp deploy/.pilot-config.XXXXXX)
  trap 'rm -f -- "$tmp"' EXIT
  dbpass=$(openssl rand -hex 24); signing=$(openssl rand -hex 32); adminpass=$(openssl rand -hex 16)
  cat > "$tmp" <<ENV
POSTGRES_USER=timetable
POSTGRES_DB=timetable
POSTGRES_PASSWORD=$dbpass
POSTGRES_PORT=55432
APP_ENV=dev
JWT_SECRET=$signing
ADMIN_LOGIN=pilot-admin
ADMIN_PASSWORD=$adminpass
SOLVER_PARALLELISM=2
SOLVER_MAX_ACTIVE_JOBS=1
WEB_BIND_ADDRESS=127.0.0.1
WEB_PORT=8080
MCP_PORT=8081
ENV
  # Atomic no-clobber publication; concurrent launches never replace old credentials.
  if ln -- "$tmp" "$cfg"; then printf 'Создан %s (доступ только владельцу).\n' "$cfg";
  elif [[ ! -f $cfg || -L $cfg ]]; then echo 'Не удалось создать файл настройки.' >&2; exit 1; fi
fi
[[ -f $cfg && -r $cfg && ! -L $cfg ]] || { echo "Не удалось прочитать $cfg." >&2; exit 1; }
if [[ $mode == --prepare ]]; then echo "Настройки готовы: $cfg. Docker не запускался."; exit 0; fi
command -v docker >/dev/null || { echo "Нужны Docker и Docker Compose. Файл $cfg сохранён." >&2; exit 1; }
docker compose version >/dev/null
# Reject remote TCP/SSH contexts. No files need to leave this machine.
endpoint=${DOCKER_HOST:-}
if [[ -z $endpoint || -n ${DOCKER_CONTEXT:-} ]]; then
  endpoint=$(docker context inspect "$(docker context show)" --format '{{.Endpoints.docker.Host}}')
fi
[[ $endpoint == unix://* ]] || { echo 'Нужен локальный Docker с Unix-сокетом.' >&2; exit 1; }
# The pilot file, not unrelated shell settings, supplies this stack's credentials.
unset POSTGRES_DB POSTGRES_USER POSTGRES_PASSWORD POSTGRES_PORT APP_ENV JWT_SECRET COOKIE_SECURE ADMIN_LOGIN ADMIN_PASSWORD SOLVER_PARALLELISM SOLVER_MAX_ACTIVE_JOBS WEB_PORT MCP_PORT
export WEB_BIND_ADDRESS=127.0.0.1
compose=(docker compose --env-file "$cfg" -p timetable-pilot -f deploy/docker-compose.yml)
if [[ $mode == --mcp ]]; then compose+=(-f deploy/docker-compose.mcp.yml); fi
"${compose[@]}" up -d --build
address=$("${compose[@]}" port web 80)
if [[ $address =~ ^127\.0\.0\.1:[0-9]+$ ]]; then
  printf 'Рабочее место: http://%s/make-timetable\n' "$address"
else
  printf 'Стек запущен. Для проверки локального порта: docker compose --env-file %s -p timetable-pilot -f deploy/docker-compose.yml port web 80\n' "$cfg"
fi
if [[ $mode == --mcp ]]; then
  mcp_address=$("${compose[@]}" port api 8081)
  if [[ $mcp_address =~ ^127\.0\.0\.1:[0-9]+$ ]]; then
    printf 'MCP: http://%s/mcp (нужен отдельный токен; см. docs/dev/mcp-and-runs.md)\n' "$mcp_address"
  else
    printf 'MCP порт не подтвердился как локальный. Проверьте конфигурацию проекта Docker.\n' >&2
    exit 1
  fi
fi
printf 'Логин и пароль первого администратора: ADMIN_LOGIN и ADMIN_PASSWORD в %s.\n' "$cfg"
printf 'Остановка (данные сохранятся): docker compose --env-file %s -p timetable-pilot -f deploy/docker-compose.yml down\n' "$cfg"
