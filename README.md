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
│   ├── inventory/            # suppliers, units, item categories, items API (suppliers.* / units.* / item_categories.* / items.*)
│   ├── sales/                # customers API (customers.*); sales, payments, refunds later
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

### Inventory API

Managed in `internal/inventory`: suppliers, units of measure, item
categories and items. Every route needs a logged-in user with the matching
permission (`suppliers.*`, `units.*`, `item_categories.*`, `items.*`);
`super_admin` passes every check.

| Method | Path | Permission | Body | Result |
|---|---|---|---|---|
| GET | `/api/v1/suppliers` | `suppliers.read` | | `200 {"suppliers": [{id, code, name, phone, email, address, contact_name, contact_phone, notes, is_active}]}` |
| POST | `/api/v1/suppliers` | `suppliers.create` | `{"code": "TPG", "name", "phone"?, "email"?, "address"?, "contact_name"?, "contact_phone"?, "notes"?}` | `201` supplier (active); `409` code exists |
| GET | `/api/v1/suppliers/:id` | `suppliers.read` | | `200` supplier |
| PUT | `/api/v1/suppliers/:id` | `suppliers.update` | the POST fields + `"is_active"` | `200` supplier; `409` code used by another supplier |
| DELETE | `/api/v1/suppliers/:id` | `suppliers.delete` | | `204`; `409` while linked to items |
| GET | `/api/v1/suppliers/:id/items` | `suppliers.read` | | `200 {"items": [{link_id, item_id, sku, name, item_is_active, supplier_sku, is_preferred}]}` |
| GET | `/api/v1/units` | `units.read` | | `200 {"units": [{id, code, name, dimension, to_base, is_active, item_count}]}` |
| POST | `/api/v1/units` | `units.create` | `{"code": "kg", "name": "Kilogram", "dimension": "mass", "to_base": "1000"}` | `201` unit (active); `409` code exists |
| GET | `/api/v1/units/:id` | `units.read` | | `200` unit |
| PUT | `/api/v1/units/:id` | `units.update` | `{"code", "name", "dimension", "to_base", "is_active"}` | `200` unit; `409` changing `dimension`/`to_base` while items use it |
| DELETE | `/api/v1/units/:id` | `units.delete` | | `204`; `409` while items use it |
| GET | `/api/v1/item-categories` | `item_categories.read` | | `200 {"item_categories": [{id, code, name, is_active, item_count}]}` |
| POST | `/api/v1/item-categories` | `item_categories.create` | `{"code": "BRD", "name": "Bread"}` | `201` category (active); `409` code or name exists |
| GET | `/api/v1/item-categories/:id` | `item_categories.read` | | `200` category |
| PUT | `/api/v1/item-categories/:id` | `item_categories.update` | `{"code", "name", "is_active"}` | `200` category |
| DELETE | `/api/v1/item-categories/:id` | `item_categories.delete` | | `204`; `409` while items use it |
| GET | `/api/v1/items` | `items.read` | | `200 {"items": [item]}` |
| GET | `/api/v1/items/options` | `items.read` | | `200 {"units": [{id, code, name, dimension, is_active}], "categories": [{id, code, name, is_active}], "suppliers": [{id, name, is_active}]}` |
| POST | `/api/v1/items` | `items.create` | `{"sku", "name", "item_type", "category_id"?, "base_unit_id", "is_sellable", "selling_price"?, "tax_rate_code"?, "shelf_life_days"?, "reorder_level"?}` | `201` item (active); `409` SKU exists |
| GET | `/api/v1/items/:id` | `items.read` | | `200` item + `in_use` |
| PUT | `/api/v1/items/:id` | `items.update` | the POST fields + `"is_active"` | `200` item + `in_use`; `409` changing the base unit of an item in use |
| DELETE | `/api/v1/items/:id` | `items.delete` | | `204` (its supplier links go too); `409` while recipes, stock movements or sale lines refer to it |
| GET | `/api/v1/items/:id/suppliers` | `items.read` | | `200 {"suppliers": [link]}`, main supplier first |
| POST | `/api/v1/items/:id/suppliers` | `items.update` | `{"supplier_id", "supplier_sku"?, "is_preferred", "note"?}` | `201 {"suppliers": [link]}`; `400` unknown or inactive supplier; `409` already linked |
| PUT | `/api/v1/items/:id/suppliers/:linkId` | `items.update` | `{"supplier_sku"?, "is_preferred", "note"?}` | `200 {"suppliers": [link]}` |
| DELETE | `/api/v1/items/:id/suppliers/:linkId` | `items.update` | | `204` |

An item is `{id, sku, name, item_type, category_id, category_name, base_unit_id, base_unit_code, base_unit_name, is_sellable, selling_price, tax_rate_code, shelf_life_days, reorder_level, is_active, created_at, updated_at}`.

A supplier link is `{id, supplier_id, supplier_code, supplier_name, supplier_is_active, supplier_sku, is_preferred, note, created_at}`.

- **Suppliers of an item** (`inventory.supplier_items`) say where the bakery
  can buy it, not what was bought (that comes with purchase orders). Only
  active suppliers can be linked; a link stays when its supplier is made
  inactive later. `is_preferred: true` makes it the item's main supplier and
  unmarks the previous one. The links belong to the item, so they need
  `items.update`, and deleting an unused item deletes them too. A supplier
  with links can't be deleted (`409`).
- **Suppliers:** `phone`, `email` and `address` are the company's;
  `contact_name` and `contact_phone` are its one PIC (person in charge).
  `notes` is up to 1000 characters.
- **Supplier's item code** (`supplier_sku` on a link, up to 50 characters,
  optional) is the supplier's own number for the item, e.g. from their price
  list (`BGS-1001`), for purchase orders later. It can't be derived from our
  codes, so it's typed in; leave it empty when the supplier has none. The
  link's `note` is up to 500 characters.
- **Supplier and category codes** follow the outlet code rule: 2 to 20
  letters, digits, `-` or `_`, stored in upper case (`tpg` becomes `TPG`),
  unique, editable. Category names are unique too; the `409` says whether
  the code or the name is taken.
- **Decimals** (`to_base`, `selling_price`, `reorder_level`) are strings in
  responses, at the column's scale (`"1000.000000"`, `"15000.00"`), so no
  precision is lost. Requests may send a string or a number. They must be
  at least 0 (`to_base` greater than 0) and fit the column: `to_base` up to
  6 decimal places, `selling_price` 2, `reorder_level` 4. More decimals are a
  `400`, not rounded.
- **Units:** codes are 1 to 20 lowercase letters, digits or `_`, starting
  with a letter (`KG` becomes `kg`). `dimension` is `mass`, `volume` or
  `count`; `to_base` says how many of the dimension's smallest unit (g, ml,
  pcs) one unit is. Once an item uses a unit, its `dimension` and `to_base`
  can't change (`409`); the code, name and active flag can.
- **Items:** SKUs are 2 to 40 letters, digits, `.`, `-` or `_`, stored in upper
  case. `item_type` is `raw_material`, `semi_finished`, `finished_good` or
  `packaging`. `selling_price` is required when `is_sellable` is true.
  `category_id` `null` (or missing) means no category. `shelf_life_days` is
  1 to 3650. A non-empty `tax_rate_code` must exist in `sales.tax_rates`; the
  app doesn't edit it yet. `PUT` replaces every field: a missing optional
  field clears it.
- **Inactive units and categories** can't be chosen for a new item or for an
  item that changes to them (`400`), but an item keeps the one it already
  has. `/items/options` lists every unit and category with `is_active`, so the
  item pages need only `items.*`, not `units.read` or `item_categories.read`.
- **Base unit lock:** `in_use` is true once stock movements, recipes or sale
  lines refer to the item. Their quantities are in its base unit, so the
  base unit can't change any more (`409`) and the item can't be deleted.
  These checks run inside the write's transaction with row locks, so a
  concurrent stock movement can't slip in between.
- Lists include inactive rows and are sorted by name. Supplier, unit and
  category names are up to 100 characters; supplier phone 3 to 30 digits,
  spaces or `+ - ( ) .`; email a plain address; address up to 500.

### Customers API

Managed in `internal/sales` (table `sales.customers`). Every route needs a
logged-in user with the matching permission (`customers.*`); `super_admin`
passes every check.

| Method | Path | Permission | Body | Result |
|---|---|---|---|---|
| GET | `/api/v1/customers?q=&limit=` | `customers.read` | | `200 {"customers": [customer], "has_more": false}` |
| POST | `/api/v1/customers` | `customers.create` | `{"name": "Budi Santoso", "phone"?, "email"?, "birth_date"?, "notes"?}` | `201` customer; `409` phone used by another customer |
| GET | `/api/v1/customers/:id` | `customers.read` | | `200` customer |
| PUT | `/api/v1/customers/:id` | `customers.update` | the POST fields | `200` customer; `409` phone used by another customer |
| DELETE | `/api/v1/customers/:id` | `customers.delete` | | `204`; `409` while a sale refers to it |

A customer is `{id, name, phone, email, birth_date, loyalty_points, notes, created_at, updated_at}`;
optional fields are `""` when not set.

- **List:** sorted by name, at most `limit` rows (default 50, 1 to 200).
  `has_more: true` means more customers match; narrow the search. `q` (up to
  100 characters) matches part of the name or email, any case. When `q`
  looks like a phone number (digits, an optional leading `+`, spaces,
  `-`, `.`, brackets), it also matches part of the phone by its digits
  (`0812 34` finds `081234567890`); `Budi 2` doesn't match phones.
  The list is paged on the server because customers keep growing, unlike
  outlets or units.
- **Phone** is optional and unique (one customer per number, so a cashier
  can look a customer up by it). Spaces, `-`, `.`, `(` and `)` are removed
  before saving, so `0812-3456-7890` is stored as `081234567890`; the result
  must be 6 to 15 digits with an optional leading `+`. No country code is
  added: `0812…` and `+62812…` are different numbers to the API.
- **Email** is a plain address, optional, not unique. **Birth date** is
  `YYYY-MM-DD`, from 1900-01-01 to today. **Notes** up to 1000 characters,
  **name** up to 100 (required).
- **Loyalty points** are read-only here: new customers start at 0, and a
  `loyalty_points` field in the body is ignored. Sales will change them.
- `PUT` replaces every field: a missing optional field clears it.
- Customers have no active flag. `DELETE` works only while no sale refers to
  the customer (no `ON DELETE CASCADE`); walk-in sales have no customer.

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
  Logout), negative cases, Outlets and positions, Inventory (suppliers, units,
  item categories, items), Customers, and Admin (roles, permissions, user access; needs a
  `super_admin` login and logs in again by itself after Logout), with test
  scripts. Login and Refresh save the access token in `accessToken`; the other
  requests send it as a Bearer token.
- `bakery-local.postman_environment.json`: `baseUrl` (`http://localhost:8080`,
  or `http://localhost:4200` to go through nginx), `username` (`owner`),
  `password`, `accessToken`, `roleId`/`userId`/`newUserId`/`jobId` (set by the Admin requests) and
  `outletId`/`positionId`/`tmpOutletId`/`tmpPositionId` (set by Outlets and positions) and
  `supplierId`/`linkSupplierId`/`unitId`/`tmpUnitId`/`categoryId`/`itemId`/`supplierLinkId` (set by Inventory) and
  `customerId` (set by Customers).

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
