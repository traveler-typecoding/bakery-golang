# bakery-golang

Go backend for the Bakery system. Owns its source, Dockerfile, and database
migrations. Orchestrated by the `bakery-infra` repo.

## Layout

```
.
├── Dockerfile                # multi-stage: dev (air hot reload) / build / prod
├── .air.toml                 # hot-reload config used by the dev target
├── go.mod                    # module bakery-golang
├── cmd/
│   ├── server/main.go        # starts the API (Gin)
│   └── seed/main.go          # creates the first owner login
├── internal/
│   ├── config/               # settings from environment variables / .env
│   ├── database/             # PostgreSQL pool (pgx)
│   ├── server/router.go      # every route, grouped under /api/v1
│   └── auth/                 # login, refresh, logout, JWT middleware
│       ├── handler.go        #   HTTP: read request, write JSON
│       ├── service.go        #   rules: password check, sessions, tokens
│       ├── repository.go     #   SQL on auth.users / user_roles / sessions
│       ├── token.go          #   JWT sign/verify, refresh token hash
│       ├── password.go       #   bcrypt
│       └── middleware.go     #   RequireAuth, RequireRole
├── migrations/               # goose SQL migrations (Up + Down in one file)
└── docs/migrations.md        # reference of every table and column
```

New business areas (`org`, `inventory`, `sales`) get their own folder under
`internal/` with the same handler → service → repository split. Handlers know
HTTP, services hold the business rules, repositories hold the SQL.
Code under `internal/` can only be imported by this module.

## Authentication

| Method | Path | Auth | Result |
|---|---|---|---|
| POST | `/api/v1/auth/login` | body `{"username","password"}` | `200` access token + user; sets `refresh_token` cookie |
| POST | `/api/v1/auth/refresh` | `refresh_token` cookie | `200` new access token + user |
| POST | `/api/v1/auth/logout` | `refresh_token` cookie | `204`; session revoked, cookie cleared |
| GET | `/api/v1/auth/me` | `Authorization: Bearer <access token>` | `200` current user and roles |

- **Access token:** JWT (HS256), valid 15 minutes (`ACCESS_TOKEN_TTL`). Claims:
  `sub` user id, `sid` session id, `roles`. Checked by `auth.RequireAuth`
  without a database call. Keep it in memory in the frontend, not in localStorage.
- **Refresh token:** random string in an HttpOnly, SameSite=Strict cookie
  limited to `/api/v1/auth`, valid 7 days from login (`REFRESH_TOKEN_TTL`).
  Only its SHA-256 hash is stored, in `auth.sessions`. It is not renewed on
  refresh, so users log in again after 7 days.
- **Logout** revokes the session, so `/refresh` stops working at once. An
  access token that was already issued keeps working until it expires (at
  most 15 minutes).
- **Deactivating** a user (`auth.users.is_active` or `org.employees.is_active`)
  blocks login and refresh. Role changes apply at the next refresh.
- Protect a route group with roles:
  `api.Group("/sales", requireAuth, auth.RequireRole("cashier", "manager"))`.

Try it (backend on port 8080, `-c`/`-b` keep the cookie between calls):

```cmd
curl -i -c cookies.txt -H "Content-Type: application/json" -d "{\"username\":\"owner\",\"password\":\"secret123\"}" http://localhost:8080/api/v1/auth/login
curl -i -H "Authorization: Bearer <access_token>" http://localhost:8080/api/v1/auth/me
curl -i -b cookies.txt -X POST http://localhost:8080/api/v1/auth/refresh
curl -i -b cookies.txt -c cookies.txt -X POST http://localhost:8080/api/v1/auth/logout
```

Postman stores and resends the cookie by itself (see **Cookies** under the
Send button). In the browser, find it under DevTools → Application → Cookies.

### Postman

Import both files from [`postman/`](postman/):

- `bakery-api.postman_collection.json`: Health, Auth (Login, Me, Refresh,
  Logout) and negative cases, with test scripts. Login and Refresh save the
  access token in `accessToken`; the other requests send it as a Bearer token.
- `bakery-local.postman_environment.json`: `baseUrl` (`http://localhost:8080`,
  or `http://localhost:4200` to go through nginx), `username` (`owner`),
  `password`, `accessToken`.

Select the **Bakery Local** environment and set the *current value* of
`password` (current values stay on your machine; don't put a real password in
the file). Then run Login, or the whole collection with the Collection Runner.
When you add endpoints, add them to the collection too.

### First user

There is no sign-up endpoint. Create the first owner with the seed command
(it creates the `owner` role if missing, an employee, the user and the role
grant, in one transaction):

```cmd
:: from this repo, with DATABASE_URL in .env
go run ./cmd/seed -username owner -name "Hans Kristian" -employee-no EMP-0001

:: or inside the dev container
docker exec -it bakery-backend go run ./cmd/seed -username owner -name "Hans Kristian" -employee-no EMP-0001
```

It asks for the password twice (8 to 72 characters).

## Configuration

| Variable | Default | Notes |
|---|---|---|
| `APP_ENV` | `development` | `development` or `production` |
| `APP_PORT` | `8080` | |
| `DATABASE_URL` | none, required | overridden by compose in Docker |
| `JWT_SECRET` | none, required | at least 32 characters; `openssl rand -base64 48` |
| `ACCESS_TOKEN_TTL` | `15m` | Go duration |
| `REFRESH_TOKEN_TTL` | `168h` | 7 days |
| `COOKIE_SECURE` | `true` in production, else `false` | Secure flag on the refresh cookie |
| `TRUSTED_PROXIES` | empty | proxies allowed to set `X-Forwarded-For` |

All of these live in this repo's `.env` (see `.env.example`). Outside Docker
the backend reads it directly. In Docker, bakery-infra's compose loads the same
file into the container (`env_file`) and overrides only `DATABASE_URL` (host
`postgres`) and `APP_PORT`. The database user, password and name are set in
`bakery-infra/.env`.

## Run locally (without Docker for the backend)

Needs Go (see `go.mod`), goose (see [Install goose](#install-goose-once)), and
a `.env` made from `.env.example` with `JWT_SECRET` filled in. Postgres still
has to run somewhere: either only the compose Postgres, or a local
PostgreSQL 16 install with the user, password and database from `.env`.

```cmd
:: Postgres only, from bakery-infra
docker compose up -d postgres

:: then from this repo
goose up             :: apply pending migrations
go run ./cmd/server  :: http://localhost:8080/health  (also checks the database)
go run ./cmd/seed -username owner -name "Hans Kristian" -employee-no EMP-0001   :: once, on an empty database
```

Port 8080 must be free, so stop the compose backend first if it is running
(`docker compose stop backend` in bakery-infra). `go run` does not reload on
changes; press Ctrl+C and run it again. `.air.toml` is meant for the Linux dev
container and does not work as-is on Windows.

The frontend's `npm start` proxies `/api` to `localhost:8080`, so it works
with this setup unchanged.

## Run standalone (just this service)

```bash
docker build --target dev -t bakery-golang:local .
docker run --rm -p 8080:8080 -e DATABASE_URL=... -e JWT_SECRET=... bakery-golang:local
# http://localhost:8080/health  (also checks the database)
```

Normally you run it via the full stack in `bakery-infra`
(`docker compose up`), which also starts Postgres.

## Migrations

`migrations/` holds versioned schema changes applied with
[goose](https://github.com/pressly/goose). These travel with the code that
depends on them.

Each file is `NNNNN_name.sql` and contains both directions:

```sql
-- +goose Up
CREATE TABLE ...;

-- +goose Down
DROP TABLE IF EXISTS ...;
```

Tables are grouped into PostgreSQL schemas by business area (created in
`00002_create_schemas.sql`):

| Schema | Tables |
|---|---|
| `org` | outlets, positions, employees, employee_assignments (+ view employee_current_assignment) |
| `auth` | roles, users, user_roles, sessions |
| `inventory` | units, item_categories, suppliers, items, recipes, recipe_lines, stock_movements |
| `sales` | tax_rates, customers, sales, sale_lines, payments |

Always write the schema name in migrations (`org.outlets`, `REFERENCES org.outlets(id)`).
goose keeps its own `goose_db_version` table in `public`.

Full reference of every migration, table and column: [docs/migrations.md](docs/migrations.md).

One table per migration, ordered so foreign-key targets are created first.
goose runs each file in its own transaction, so don't add `BEGIN/COMMIT`.
Never edit a migration that has already run somewhere; add a new one instead.
Applied versions are recorded in the `goose_db_version` table.

### Install goose (once)

```cmd
go install github.com/pressly/goose/v3/cmd/goose@latest
```

### Run (from this repo, with the compose Postgres up)

goose reads its settings (`GOOSE_DRIVER`, `GOOSE_DBSTRING`,
`GOOSE_MIGRATION_DIR`) from a `.env` file in the folder you run it from, so
nothing has to be `set` in each new terminal. `.env` is not committed; create
it once from the template:

```cmd
copy .env.example .env
```

Then, from this repo:

```cmd
goose env           :: show the settings goose picked up
goose status        :: list applied / pending migrations
goose up            :: apply all pending
goose down          :: roll back the last one
goose create -s add_something sql   :: new file with the next number
```

If you changed the user, password, database or port in `bakery-infra/.env`,
change `GOOSE_DBSTRING` in `.env` to match.

> Note: `bakery-infra/db/init/*.sql` runs only once, on an empty Postgres
> volume, for first-boot bootstrap. Real schema evolution belongs here in
> `migrations/`.

## Image publishing

CI builds the `prod` target and pushes a tagged image; `bakery-infra` then
references that tag via `BACKEND_IMAGE`.

```bash
docker build --target prod -t registry.example.com/bakery/golang:<tag> .
docker push registry.example.com/bakery/golang:<tag>
```
