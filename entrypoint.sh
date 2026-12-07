#!/bin/sh
set -e

cd /app
touch /app/.env

echo "Waiting for PostgreSQL at ${KAWAA_DB_HOST}:${KAWAA_DB_PORT}..."
i=0
until nc -z "${KAWAA_DB_HOST}" "${KAWAA_DB_PORT}" >/dev/null 2>&1; do
  i=$((i + 1))
  if [ "$i" -ge 30 ]; then
    echo "Timed out waiting for PostgreSQL" >&2
    exit 1
  fi
  sleep 2
done

# Use the Managed Postgres owner user if CREATEROLE isn't available
export KAWAA_DB_USER="${KAWAA_DB_MIGRATE_USER}"
export KAWAA_DB_PASSWORD="${KAWAA_DB_MIGRATE_PASSWORD}"

echo "Running database migrations..."
/app/kawaa-migrate up

echo "Starting kawaa-api on ${KAWAA_HTTP_ADDR:-127.0.0.1:8080}..."
/app/kawaa-api &
API_PID=$!

trap 'kill -TERM "$API_PID" 2>/dev/null || true; exit 0' TERM INT

j=0
until wget -qO- http://127.0.0.1:8080/healthz >/dev/null 2>&1 || [ "$j" -ge 15 ]; do
  j=$((j + 1))
  sleep 1
done

echo "Starting nginx on port 80..."
nginx -g "daemon off;" &
NGINX_PID=$!

while kill -0 "$API_PID" 2>/dev/null && kill -0 "$NGINX_PID" 2>/dev/null; do
  sleep 2
done

echo "A process exited; shutting down..."
kill -TERM "$API_PID" "$NGINX_PID" 2>/dev/null || true
exit 1
