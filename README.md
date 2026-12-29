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
│   └── seed/main.go          # permission list + a login with a role (first super admin)
├── internal/
│   ├── config/               # settings from environment variables / .env
│   ├── database/             # PostgreSQL pool (pgx)
│   ├── server/router.go      # every route, grouped under /api/v1
│   ├── access/               # super admin API: roles, permissions, user access
│   ├── org/                  # outlets and positions API (outlets.* / positions.* permissions)
│   └── auth/                 # login, refresh, logout, JWT middleware
│       ├── handler.go        #   HTTP: read request, write JSON
│       ├── service.go        #   rules: password check, sessions, tokens
│       ├── repository.go     #   SQL on auth.users / roles / permissions / sessions
│       ├── token.go          #   JWT sign/verify, refresh token hash
│       ├── password.go       #   bcrypt
│       ├── permission.go     #   super_admin, actions, resource list
│       └── middleware.go     #   RequireAuth, RequirePermission, RequireRole, RequireSuperAdmin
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
| GET | `/api/v1/auth/me` | `Authorization: Bearer <access token>` | `200` current user, roles and permissions |

- **Access token:** JWT (HS256), valid 15 minutes (`ACCESS_TOKEN_TTL`). Claims:
  `sub` user id, `sid` session id, `roles`, `perms` (effective permissions such
  as `outlets.create`). Checked by `auth.RequireAuth` without a database call.
  Keep it in memory in the frontend, not in localStorage.
- **Refresh token:** random string in an HttpOnly, SameSite=Strict cookie
  limited to `/api/v1/auth`, valid 7 days from login (`REFRESH_TOKEN_TTL`).
  Only its SHA-256 hash is stored, in `auth.sessions`. It is not renewed on
  refresh, so users log in again after 7 days.
- **Logout** revokes the session, so `/refresh` stops working at once. An
  access token that was already issued keeps working until it expires (at
  most 15 minutes).
- **Deactivating** a user (`auth.users.is_active` or `org.employees.is_active`)
  blocks login and refresh. Role and permission changes apply at the next refresh.

### Permissions

- A user's permissions are those of all their roles, changed by their own `allow`/`deny` rows in `auth.user_permissions`.
  Tables and rules: [docs/migrations.md](docs/migrations.md) (00025 to 00027).
- `super_admin` is the root role: it passes every check, and only it may
  manage permissions (`auth.RequireSuperAdmin()`). Only `cmd/seed` grants it.
- Protect each route with a permission:
  `outlets.POST("", auth.RequirePermission("outlets", auth.ActionCreate), h.create)`.
  In a handler, `id.Can("outlets", auth.ActionDelete)` gives the same answer.
- New resource: add it to `auth.Resources` in `internal/auth/permission.go`,
  then run `cmd/seed` again to insert its create/read/update/delete rows.

### Admin API (super_admin only)

Managed in `internal/access`. The app, the API, the login response and the
token all use the word **role**. Permissions and roles in request bodies are
codes (`outlets.read`, `staff`), not ids.

| Method | Path | Body | Result |
|---|---|---|---|
| GET | `/api/v1/admin/permissions` | | `200 {"permissions": [{code, resource, action, description}]}` |
| GET | `/api/v1/admin/roles` | | `200 {"roles": [{id, code, name, built_in, user_count, permissions}]}` |
| POST | `/api/v1/admin/roles` | `{"code": "staff", "name": "Staff"}` | `201` role; `409` code exists |
| GET | `/api/v1/admin/roles/:id` | | `200` role |
| PUT | `/api/v1/admin/roles/:id` | `{"name": "Store Staff"}` | `200` role (the code can't change) |
| PUT | `/api/v1/admin/roles/:id/permissions` | `{"permissions": ["outlets.read"]}` | `200` role |
| DELETE | `/api/v1/admin/roles/:id` | | `204`; `409` while users hold it |
| GET | `/api/v1/admin/users` | | `200 {"users": [{id, username, full_name, employee_no, hire_date, is_active, login_active, employee_active, roles}]}` |
| POST | `/api/v1/admin/users` | `{"username", "password", "full_name", "employee_no", "hire_date"?, "roles"?, "outlet_id"?, "position_id"?}` | `201` user access; creates the employee record, the login and (with an outlet and a position) the first job; `409` username or employee number used |
| GET | `/api/v1/admin/users/:id` | | `200` user access: user + `is_super_admin`, `overrides`, `permissions` (effective), `assignments`, `job_history` |
| PUT | `/api/v1/admin/users/:id` | `{"username", "full_name", "login_active"}` | `200` user access; `400` for turning off your own login |
| PUT | `/api/v1/admin/users/:id/password` | `{"password"}` | `204`; the user's sessions are revoked (logged out everywhere) |
| PUT | `/api/v1/admin/users/:id/roles` | `{"roles": ["staff"]}` | `200` user access |
| PUT | `/api/v1/admin/users/:id/permissions` | `{"overrides": [{"permission": "outlets.create", "effect": "allow"}]}` | `200` user access |
| POST | `/api/v1/admin/users/:id/assignments` | `{"outlet_id", "position_id", "valid_from"?, "is_primary", "change_reason", "note"?}` | `201` user access; `409` overlaps a planned main job or the same job |
| PUT | `/api/v1/admin/users/:id/assignments/:assignmentId/end` | `{"valid_to": "2026-07-01"}` | `200` user access; `409` job already ended |

- The `PUT .../permissions` and `PUT .../roles` calls replace the whole list.
  `[]` clears it; a missing field is a `400`, so a bad request can't wipe it.
- The `super_admin` role (`built_in: true`) can't be renamed, given
  permissions or deleted (`409`). It can't be given or taken away through
  `PUT /users/:id/roles` either: asking for it is a `400`, and a user who
  has it keeps it. Only `cmd/seed` grants it.
- Usernames are 3 to 50 lowercase letters, digits, `.`, `-` or `_`;
  passwords 8 to 72 characters (the same rule as `cmd/seed`). Users aren't
  deleted, because sales and other rows refer to them; turn their login off
  instead. `is_active` (can log in) needs both `login_active` and the
  employee record's `employee_active`.
- Unknown permission or role codes are a `400` that lists them. Other errors
  are `404` (no such role or user) and `403` for callers who aren't super admins.
- Changes reach the user's access token at their next refresh (at most 15 minutes).
- `outlet_id` and `position_id` on `POST /users` are optional, but both or
  neither (`400` otherwise). Both must exist and be active. They become one
  `org.employee_assignments` row: `is_primary` true, from the hire date,
  `change_reason` `hire`. `assignments` in user access lists the jobs that
  haven't ended (current or starting later), primary first:
  `{id, outlet_id, outlet_code, outlet_name, position_id, position_code, position_name, is_primary, valid_from, valid_to, change_reason, note}`.
  `job_history` lists the jobs that have ended (`valid_to` today or
  earlier) in the same shape, most recently ended first.
- An employee can hold several positions at several outlets at once, e.g.
  Store Manager in Jakarta (main job) and Baker in Bandung (extra job).
  At most one job is the main job at any time.
- Jobs keep their history: changing one ends the old row instead of
  overwriting it. Dates are half-open like the table: `valid_from` is the
  first day of a job, `valid_to` the first day without it (`null` = no end).
  - `POST .../assignments` adds a job from `valid_from` (default today, not
    before the hire date; outlet and position must be active). With
    `is_primary: true` it becomes the main job: every main job that still
    applies on `valid_from` ends then, or is removed if it starts that same
    day. A main job that only starts after `valid_from` is a `409` (end it
    first). With `is_primary: false` it is an extra job. `change_reason` is
    one of `hire`, `promotion`, `demotion`, `transfer`, `position_change`,
    `additional`, `other`; `note` is up to 500 characters.
  - `PUT .../assignments/:assignmentId/end` sets `valid_to`. It can't be
    before the start date (`400`); on the start date it removes the job,
    which is how a job entered by mistake is fixed. A job that has already
    ended (`valid_to` today or earlier) can't be changed (`409`).
  - Both lock the employee row, so two admins changing the same employee's
    jobs are applied one after the other.

### Outlets and positions API

Managed in `internal/org`. Every route needs a logged-in user with the
matching permission; `super_admin` passes every check.

| Method | Path | Permission | Body | Result |
|---|---|---|---|---|
| GET | `/api/v1/outlets` | `outlets.read` | | `200 {"outlets": [{id, code, name, address, is_active, created_at, updated_at}]}` |
| POST | `/api/v1/outlets` | `outlets.create` | `{"code": "JKT-01", "name": "Jakarta Central", "address"?}` | `201` outlet (active); `409` code exists |
| GET | `/api/v1/outlets/:id` | `outlets.read` | | `200` outlet |
| PUT | `/api/v1/outlets/:id` | `outlets.update` | `{"code", "name", "address"?, "is_active"}` | `200` outlet |
| DELETE | `/api/v1/outlets/:id` | `outlets.delete` | | `204`; `409` while anything refers to it |
| GET | `/api/v1/positions` | `positions.read` | | `200 {"positions": [{id, code, name, is_active}]}` |
| POST | `/api/v1/positions` | `positions.create` | `{"code": "baker", "name": "Baker"}` | `201` position (active); `409` code exists |
| GET | `/api/v1/positions/:id` | `positions.read` | | `200` position |
| PUT | `/api/v1/positions/:id` | `positions.update` | `{"code", "name", "is_active"}` | `200` position |
| DELETE | `/api/v1/positions/:id` | `positions.delete` | | `204`; `409` while an employee assignment refers to it |

- Outlet codes are 2 to 20 letters, digits, `-` or `_`, stored in upper case
  (`jkt-01` becomes `JKT-01`). Position codes follow the role code rule: 2 to
  50 lowercase letters, digits or `_`, starting with a letter. Names are up to
  100 characters, addresses up to 500 (empty is stored as NULL, returned as `""`).
- Codes can be changed with `PUT`, because other rows refer to the id.
  `is_active` is required on `PUT`, so a forgotten field can't deactivate.
- Lists include inactive rows. Inactive outlets and positions can't be given
  to new users.
- `DELETE` only works while nothing refers to the row: the foreign keys have
  no `ON DELETE CASCADE`, so an outlet with employee assignments, sales or
  stock movements (or a position anyone held) gives `409`. Make it inactive instead.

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

- `bakery-api.postman_collection.json`: Health, Auth (Login, Me, Refresh),
  Logout), negative cases, Outlets and positions, and Admin (roles, permissions, user access; needs a
  `super_admin` login and logs in again by itself after Logout), with test
  scripts. Login and Refresh save the access token in `accessToken`; the other
  requests send it as a Bearer token.
- `bakery-local.postman_environment.json`: `baseUrl` (`http://localhost:8080`,
  or `http://localhost:4200` to go through nginx), `username` (`owner`),
  `password`, `accessToken`, `roleId`/`userId`/`newUserId`/`jobId` (set by the Admin requests) and
  `outletId`/`positionId`/`tmpOutletId`/`tmpPositionId` (set by Outlets and positions).

Select the **Bakery Local** environment and set the *current value* of
`password` (current values stay on your machine; don't put a real password in
the file). Then run Login, or the whole collection with the Collection Runner.
When you add endpoints, add them to the collection too.

### First user

There is no sign-up endpoint. Create the first super admin with the seed
command. One run does everything, in one transaction: it inserts any missing
permission rows, creates the `super_admin` role if missing, creates the
employee and the user, and gives the user the role.

```cmd
:: from this repo, with DATABASE_URL in .env
go run ./cmd/seed -username owner -name "Hans Kristian" -employee-no EMP-0001 -role super_admin

:: or inside the dev container
docker exec -it bakery-backend go run ./cmd/seed -username owner -name "Hans Kristian" -employee-no EMP-0001 -role super_admin
```

It asks for the password twice (8 to 72 characters).

- `-role` defaults to `super_admin`, so it can be left out for the first user.
  It can also name any existing role, e.g. `-role staff` (create the role
  on the Roles page first). Every flag needs its dash: `role super_admin`
  without it is rejected.
- For an existing username, only `-username` and `-role` are needed and no
  password is asked. That gives the user the role (keeping their other roles)
  and inserts the permission rows of resources added since the last run.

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
go run ./cmd/seed -username owner -name "Hans Kristian" -employee-no EMP-0001 -role super_admin   :: once, on an empty database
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
| `auth` | roles, users, user_roles, sessions, permissions, role_permissions, user_permissions |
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
