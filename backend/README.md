# Kawaa backend (Go + Gin)

Modular monolith API. See the [implementation plan](../readme.md), the [API contract](../api/openapi.yaml) and the [architecture decisions](../docs/adr/).

## Quick start

From the repository root (Git Bash on Windows):

```sh
./run-host.sh              # preflight, build if sources changed, migrate, run the API (Ctrl+C stops)
./run-host.sh --admin      # create a platform administrator (prompts)
./run-host.sh --test       # run the test suite first
./run-host.sh --help       # all options
```

On first run it creates `backend/.env` from `.env.example` with a random JWT secret, then asks you to fill in the two database passwords. Logs go to `backend/.host.log`.

## Prerequisites

- Go 1.27+
- PostgreSQL 18, either installed on the machine (option A) or in Docker (option B). No extensions are required.

## First-time setup

### Option A: PostgreSQL installed on the machine

Run once in `psql` as the `postgres` superuser:

```sql
CREATE DATABASE kawaa_db;
-- The API's login: not the table owner and cannot bypass row-level security.
CREATE ROLE kawaa_app LOGIN NOBYPASSRLS PASSWORD '<choose a password>';
```

Then copy `.env.example` to `backend/.env` and fill in the two passwords. Host, port, database name and users already default to this setup:

```
KAWAA_DB_HOST=localhost
KAWAA_DB_PORT=5432
KAWAA_DB_NAME=kawaa_db
KAWAA_DB_USER=kawaa_app
KAWAA_DB_PASSWORD=<app password>
KAWAA_DB_MIGRATE_USER=postgres
KAWAA_DB_MIGRATE_PASSWORD=<superuser password>
```

The API connects as `KAWAA_DB_USER`. Migrations and tests connect as `KAWAA_DB_MIGRATE_USER`. Tests create their own `kawaa_test_*` databases on the same server.

The API's connection pool is sized with `KAWAA_DB_MAX_CONNS` (default: the number of CPUs, at least 4), `KAWAA_DB_MIN_CONNS` (default 0), `KAWAA_DB_MAX_CONN_LIFETIME` (default `1h`) and `KAWAA_DB_MAX_CONN_IDLE_TIME` (default `30m`). Keep the maximum, times the number of API instances, below PostgreSQL's `max_connections`. The System health page shows how many are in use.

Stuck work is cut off: a request has `KAWAA_REQUEST_TIMEOUT` (default `45s`, under the server's 60s write limit) including its wait for a connection, and the API's connections set PostgreSQL's `statement_timeout` (`KAWAA_DB_STATEMENT_TIMEOUT`, `30s`), `lock_timeout` (`KAWAA_DB_LOCK_TIMEOUT`, `10s`) and `idle_in_transaction_session_timeout` (`KAWAA_DB_IDLE_TX_TIMEOUT`, `1m`). `0` lifts a limit. A request cut off this way is answered `503 server_busy`. Migrations are not limited. Behind PgBouncer, add these three to its `ignore_startup_parameters` or set them on the role instead.

Passwords are hashed a few at a time (`KAWAA_PASSWORD_CHECKS`, default one per CPU and at least 2), as each takes about 19 MB and a core. A request that gets no turn within 5 seconds is answered `503 server_busy`.

At most `KAWAA_MAX_IN_FLIGHT` requests (default 200, `0` no limit) are handled at once; more are answered `503 server_busy` with `Retry-After`. The health checks, the live socket and the app download are left out. Request bodies are limited to `KAWAA_MAX_BODY_KB` (default 2048), answered `413 body_too_large`; `/attachments` keeps its own 5 MB file limit.

Sign-in (`/auth/login` and the two-factor steps, counted together; not token refresh) allows each client address `KAWAA_SIGNIN_PER_MINUTE` requests (default 60, `0` off), then answers `429 too_many_requests` with `Retry-After`. Behind Nginx, send the client's address (`proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;`) and set `KAWAA_TRUSTED_PROXIES=127.0.0.1`: with the header but no trusted proxy the limit is not applied (the log says so), and without the header everybody shares one allowance.

[deploy/nginx/kawaa.conf](../deploy/nginx/kawaa.conf) is an Nginx site that does this, serves the dashboard beside the API, and limits each client address: 20 API requests a second (bursts of 200) and 50 open at once, 100 live sockets (2000 in all) and 10 app downloads. Use it with `KAWAA_HTTP_ADDR=127.0.0.1:8080`, so that nobody reaches the API around it; its first lines say how to install it. A flood that fills the server's link has to be stopped before it arrives, by a service such as Cloudflare.

For a development machine, set `listen_addresses = 'localhost'` in `postgresql.conf`.

### Attached files (payment slips, receipts)

Files are kept in an S3-compatible store, MinIO in development and production. Set `KAWAA_S3_ENDPOINT`, `KAWAA_S3_ACCESS_KEY` and `KAWAA_S3_SECRET_KEY` (and optionally `KAWAA_S3_BUCKET`, default `kawaa-attachments`, and `KAWAA_S3_REGION`); the bucket is created on start. `deploy/docker-compose.yml` has a `minio` service on `127.0.0.1:9100` (console on 9101). With no endpoint, attaching is switched off and the rest of the API works; in production the endpoint is required. The API talks to the store with its own small Signature V4 client (`internal/platform/objectstore`), so there is no SDK dependency. Behind Nginx, allow request bodies of at least 6 MB (`client_max_body_size 6m;`) on `/api/`, since slips are uploaded through the API.

### Option B: Docker

```sh
docker compose -f deploy/docker-compose.yml up -d     # from the repo root: Postgres :5433, Redis :6380
```

The container creates `kawaa_app` itself. In `.env`, use the Docker values listed in the comment in `.env.example` (port 5433, and so on).

### Then, in both cases

```sh
cd backend
cp .env.example .env            # if not done yet; set the DB passwords and a long random KAWAA_JWT_SECRET
go run ./cmd/migrate up
go run ./cmd/migrate create-platform-admin -email admin@kawaa.local -name "Platform Admin" -password "<at least 12 chars>"
go run ./cmd/api                                      # http://localhost:8080
```

## Try it

```sh
# Log in as the platform admin
curl -s -X POST localhost:8080/api/v1/auth/login -H 'Content-Type: application/json' \
  -d '{"identifier":"admin@kawaa.local","password":"<password>"}'

# Create a cooperative with its first administrator (use the access_token from above)
curl -s -X POST localhost:8080/api/v1/organizations -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"code":"MUSANZE-COOP","name":"Musanze Coffee Cooperative","type":"cooperative",
       "admin":{"phone":"0788111222","full_name":"Coop Admin","password":"coop-admin-pass"}}'
```

Log in as the cooperative admin (identifier `0788111222`). They are switched into their cooperative automatically and can create facilities (`POST /api/v1/facilities`) and members (`POST /api/v1/members`).

## Tests

```sh
go test ./...
```

Integration tests read `backend/.env`, create a throwaway database per test (named `kawaa_test_*`, dropped afterwards) and run as the restricted `kawaa_app` role, so row-level security is exercised for real. They are **skipped** when the database is unreachable. In CI, set `KAWAA_TEST_REQUIRE_DB=1` to make them fail instead.

## Layout

```
cmd/api            HTTP server
cmd/migrate        migrations + bootstrap of the first platform admin
migrations/        SQL migrations (embedded in the binaries)
internal/platform  config, db (tenant-scoped transactions), auth, authz, audit, httpx
internal/modules   business modules: identity, organizations, farmers, agents, transport, catalog, sessions, pricing, collection, offline (more to come)
internal/server    router wiring
```

## Conventions

- **Every query runs in `db.InTx(ctx, pool, principal.Scope(), ...)`**, which sets the RLS context. See [ADR 0001](../docs/adr/0001-tenant-isolation.md).
- IDs are UUIDv7 (`ids.New()`), safe to generate offline.
- Errors are RFC 9457 problem details with a stable `code`. Return `httpx.*` errors from services.
- Timestamps are UTC.
- Permissions are checked by code (`authz.RequirePermission("farmer.create")`), never by role name. Use `Grants.HasAt` for facility-level checks.
- Audit every state change with `audit.Write` inside the same transaction.
- Request bodies reject unknown fields.
