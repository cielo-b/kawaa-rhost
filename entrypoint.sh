#!/bin/sh
set -e

cd /app

# Create a minimal .env file if missing (kawaa loads .env if present; env vars override or fill)
touch /app/.env

# Wait for Postgres to accept connections
MIGRATE_URI="postgresql://${KAWAA_DB_MIGRATE_USER}:${KAWAA_DB_MIGRATE_PASSWORD}@${KAWAA_DB_HOST}:${KAWAA_DB_PORT}/${KAWAA_DB_NAME}?sslmode=${KAWAA_DB_SSLMODE:-disable}"

echo "Waiting for PostgreSQL at ${KAWAA_DB_HOST}:${KAWAA_DB_PORT}..."
i=0
until psql "$MIGRATE_URI" -c "SELECT 1" >/dev/null 2>&1; do
  i=$((i + 1))
  if [ "$i" -ge 30 ]; then
    echo "Timed out waiting for PostgreSQL" >&2
    exit 1
  fi
  sleep 2
done

# Ensure restricted kawaa_app role exists if DB user has CREATEROLE; otherwise fall back to migrate user
if [ -n "${KAWAA_DB_USER}" ] && [ "${KAWAA_DB_USER}" != "${KAWAA_DB_MIGRATE_USER}" ]; then
  if ! psql "$MIGRATE_URI" -tAc "SELECT 1 FROM pg_roles WHERE rolname='${KAWAA_DB_USER}'" | grep -q 1; then
    echo "Creating role ${KAWAA_DB_USER}..."
    if ! psql "$MIGRATE_URI" -v app_password="${KAWAA_DB_PASSWORD}" -c "CREATE ROLE ${KAWAA_DB_USER} LOGIN NOBYPASSRLS PASSWORD :'app_password'" >/dev/null 2>&1; then
      echo "Could not create role ${KAWAA_DB_USER} (likely no CREATEROLE); falling back to ${KAWAA_DB_MIGRATE_USER}"
      export KAWAA_DB_USER="${KAWAA_DB_MIGRATE_USER}"
      export KAWAA_DB_PASSWORD="${KAWAA_DB_MIGRATE_PASSWORD}"
    fi
  fi
fi

echo "Running database migrations..."
/app/kawaa-migrate up

echo "Starting kawaa-api on ${KAWAA_HTTP_ADDR:-127.0.0.1:8080}..."
/app/kawaa-api &
API_PID=$!

trap 'kill -TERM "$API_PID" 2>/dev/null || true; exit 0' TERM INT

# Wait briefly for API to bind before Nginx starts receiving traffic
j=0
until wget -qO- http://127.0.0.1:8080/healthz >/dev/null 2>&1 || [ "$j" -ge 15 ]; do
  j=$((j + 1))
  sleep 1
done

echo "Starting nginx on port 80..."
nginx -g "daemon off;" &
NGINX_PID=$!

# Exit if either process exits
while kill -0 "$API_PID" 2>/dev/null && kill -0 "$NGINX_PID" 2>/dev/null; do
  sleep 2
done

echo "A process exited; shutting down..."
kill -TERM "$API_PID" "$NGINX_PID" 2>/dev/null || true
exit 1
