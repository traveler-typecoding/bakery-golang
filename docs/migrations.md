# Database migrations: reference

Describes every file in `migrations/` as of version **00028**.
Database: PostgreSQL 16. Migration tool: [goose](https://github.com/pressly/goose).
Update this document whenever you add a migration.

## Conventions

- **File format:** one file per change, `NNNNN_name.sql`, with a `-- +goose Up` and a `-- +goose Down` section. goose runs each file in its own transaction.
- **Primary keys:** `id bigint GENERATED ALWAYS AS IDENTITY` (the database assigns it; the app cannot insert its own value).
- **Text:** `text` everywhere; no `varchar(n)` length limits.
- **Money:** `numeric(18,2)`. Quantities: `numeric(18,4)`. Tax rates: `numeric(7,4)`, where `0.1100` = 11%.
- **Time:** `timestamptz`, defaulting to `now()`. Plain dates use `date`.
- **Enumerations:** stored as `text` with a `CHECK (... IN (...))` list.
- **Schema names:** always written out, e.g. `org.outlets`, `REFERENCES org.outlets(id)`.
- **Applied versions:** recorded by goose in `public.goose_db_version`.
- **No business logic in the database.** No calculations, triggers, functions or cascading deletes (`ON DELETE CASCADE`): a row that other rows still reference cannot be deleted. Totals, tax, stock on hand, the append-only ledger rule and permission checks all live in the Go backend. The database only enforces the shape of the data: `NOT NULL`, foreign keys, `UNIQUE`, enum and simple single-column `CHECK`s (e.g. `>= 0`), and the exclusion constraints in 00008, which stop overlaps that two concurrent requests could otherwise both create.
- **Indexes:** PostgreSQL does not index foreign-key columns by itself. Each table's migration creates the indexes it needs.
- **Database user:** one user (`POSTGRES_USER`) for migrations and the backend, for now.

## Schemas

| Schema | Purpose | Objects |
|---|---|---|
| `org` | Company structure: outlets, jobs, people | outlets, positions, employees, employee_assignments, view employee_current_assignment |
| `auth` | Login and permissions | roles, users, user_roles, sessions, permissions, role_permissions, user_permissions |
| `inventory` | What is stocked, how it is made, how it moves | units, item_categories, suppliers, items, supplier_items, recipes, recipe_lines, stock_movements |
| `sales` | POS and customers | tax_rates, customers, sales, sale_lines, payments, refunds, refund_lines |
| `public` | PostgreSQL default | extension btree_gist, goose_db_version |

## Migration list

| Version | File | Schema | Creates | Depends on |
|---|---|---|---|---|
| 00001 | `00001_enable_btree_gist.sql` | public | extension `btree_gist` | none |
| 00002 | `00002_create_schemas.sql` | none | schemas `org`, `auth`, `inventory`, `sales` | none |
| 00003 | `00003_create_outlets.sql` | org | `outlets` | 00002 |
| 00004 | `00004_create_positions.sql` | org | `positions` | 00002 |
| 00005 | `00005_create_employees.sql` | org | `employees` | 00002 |
| 00006 | `00006_create_roles.sql` | auth | `roles` | 00002 |
| 00007 | `00007_create_users.sql` | auth | `users` | 00005 |
| 00008 | `00008_create_employee_assignments.sql` | org | `employee_assignments`, view `employee_current_assignment` | 00001, 00003, 00004, 00005, 00007 |
| 00009 | `00009_create_tax_rates.sql` | sales | `tax_rates` | 00002 |
| 00010 | `00010_create_units.sql` | inventory | `units` | 00002 |
| 00011 | `00011_create_item_categories.sql` | inventory | `item_categories` | 00002 |
| 00012 | `00012_create_suppliers.sql` | inventory | `suppliers` | 00002 |
| 00013 | `00013_create_items.sql` | inventory | `items` | 00010, 00011 |
| 00014 | `00014_create_recipes.sql` | inventory | `recipes` | 00013 |
| 00015 | `00015_create_recipe_lines.sql` | inventory | `recipe_lines` | 00013, 00014 |
| 00016 | `00016_create_stock_movements.sql` | inventory | `stock_movements` | 00003, 00007, 00013 |
| 00017 | `00017_create_customers.sql` | sales | `customers` | 00002 |
| 00018 | `00018_create_sales.sql` | sales | `sales` | 00003, 00007, 00017 |
| 00019 | `00019_create_sale_lines.sql` | sales | `sale_lines` | 00013, 00018 |
| 00020 | `00020_create_payments.sql` | sales | `payments` | 00018 |
| 00021 | `00021_create_user_roles.sql` | auth | `user_roles` | 00006, 00007 |
| 00022 | `00022_create_sessions.sql` | auth | `sessions` | 00007 |
| 00023 | `00023_create_refunds.sql` | sales | `refunds` | 00007, 00018 |
| 00024 | `00024_create_refund_lines.sql` | sales | `refund_lines` | 00019, 00023 |
| 00025 | `00025_create_permissions.sql` | auth | `permissions` | 00002 |
| 00026 | `00026_create_role_permissions.sql` | auth | `role_permissions` | 00006, 00007, 00025 |
| 00027 | `00027_create_user_permissions.sql` | auth | `user_permissions` | 00007, 00025 |
| 00028 | `00028_create_supplier_items.sql` | inventory | `supplier_items` | 00007, 00012, 00013 |

`goose down` reverses them in the opposite order. Every Down step drops only what its Up step created.

## Relationships

```mermaid
erDiagram
    outlets ||--o{ employee_assignments : "has staff"
    positions ||--o{ employee_assignments : "held as"
    employees ||--o{ employee_assignments : "works as"
    employees ||--o| users : "logs in as"
    users ||--o{ user_roles : "has"
    roles ||--o{ user_roles : "granted to"
    users ||--o{ sessions : "logged in via"
    roles ||--o{ role_permissions : "allows"
    permissions ||--o{ role_permissions : "granted to role"
    users ||--o{ user_permissions : "overridden for"
    permissions ||--o{ user_permissions : "granted to user"
    item_categories ||--o{ items : "groups"
    units ||--o{ items : "base unit of"
    suppliers ||--o{ supplier_items : "supplies"
    items ||--o{ supplier_items : "bought from"
    items ||--o{ recipes : "is output of"
    recipes ||--|{ recipe_lines : "contains"
    items ||--o{ recipe_lines : "is input in"
    outlets ||--o{ stock_movements : "at"
    items ||--o{ stock_movements : "moves"
    outlets ||--o{ sales : "sold at"
    customers |o--o{ sales : "buys"
    users ||--o{ sales : "cashier of"
    sales ||--|{ sale_lines : "contains"
    items ||--o{ sale_lines : "sold as"
    sales ||--o{ payments : "paid by"
    sales ||--o{ refunds : "refunded by"
    refunds ||--|{ refund_lines : "contains"
    sale_lines ||--o{ refund_lines : "returned as"
```

Not drawn, to keep the diagram readable: `created_by` / `granted_by` / `requested_by` / `decided_by` / `completed_by` / `cancelled_by` columns pointing to `auth.users`, and `tax_rates`, which has no foreign keys (`items.tax_rate_code` matches `tax_rates.code` by value).

---

## 00001 · Extension `btree_gist`

Lets a GiST exclusion constraint combine `=` on a `bigint` column with `&&` (overlap) on a date range. Used by both exclusion constraints in `org.employee_assignments`. Ships with PostgreSQL and is installed in `public`.

Down: `DROP EXTENSION IF EXISTS btree_gist`.

## 00002 · Schemas

Creates `org`, `auth`, `inventory`, `sales`. Down drops them **without** `CASCADE`, so it fails if any table is still inside instead of deleting data.

## 00003 · `org.outlets`

Bakery branches.

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| code | text | required, unique |
| name | text | required |
| address | text | |
| is_active | boolean | required, default `true` |
| created_at | timestamptz | required, default `now()` |
| updated_at | timestamptz | required, default `now()` |

## 00004 · `org.positions`

Job titles (HR side), e.g. `baker`, `cashier`, `store_manager`. Separate from software roles.

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| code | text | required, unique |
| name | text | required |
| is_active | boolean | required, default `true` |

## 00005 · `org.employees`

People employed by the bakery. Current job and outlet are **not** stored here; see `employee_assignments`. Sensitive payroll data (NIK, NPWP, bank account, BPJS) is planned for a separate table in the payroll phase.

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| employee_no | text | required, unique |
| full_name | text | required |
| phone | text | |
| email | text | |
| employment_type | text | required, default `permanent`; one of `permanent`, `contract`, `daily`, `part_time` |
| hire_date | date | required |
| end_date | date | |
| is_active | boolean | required, default `true` |
| created_at | timestamptz | required, default `now()` |
| updated_at | timestamptz | required, default `now()` |

## 00006 · `auth.roles`

Software permission roles, e.g. `owner`, `manager`, `cashier`, `baker`, `accountant`. What each role may do is in `auth.role_permissions` (00026). The code `super_admin` is reserved for the root user: the backend lets it do everything without any `role_permissions` rows, only it may manage roles and permissions, and only `cmd/seed` grants it (the API must refuse to).

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| code | text | required, unique |
| name | text | required |

## 00007 · `auth.users`

Logins. One login per employee. Roles are in `auth.user_roles` (00021).

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| employee_id | bigint | required, **unique**, FK → `org.employees(id)` |
| username | text | required, unique |
| password_hash | text | required (store a hash such as bcrypt/argon2, never the password) |
| is_active | boolean | required, default `true` |
| last_login_at | timestamptz | |
| created_at | timestamptz | required, default `now()` |

## 00008 · `org.employee_assignments` + view `org.employee_current_assignment`

One row per period an employee held a position at an outlet. Period is half-open `[valid_from, valid_to)`; `valid_to` NULL means current. An employee may hold **several jobs at once** (e.g. baker + store manager) and the same job at several outlets.

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| employee_id | bigint | required, FK → `org.employees(id)` |
| outlet_id | bigint | required, FK → `org.outlets(id)` |
| position_id | bigint | required, FK → `org.positions(id)` |
| is_primary | boolean | required, default `false`; the main job for payroll and reports |
| valid_from | date | required |
| valid_to | date | must be after `valid_from` if set |
| change_reason | text | required; one of `hire`, `promotion`, `demotion`, `transfer`, `position_change`, `additional`, `other` |
| note | text | |
| created_by | bigint | FK → `auth.users(id)` |
| created_at | timestamptz | required, default `now()` |

Rules enforced by the database:
- **Same job can't overlap itself:** exclusion on (employee, outlet, position, period).
- **At most one primary job at a time:** exclusion on (employee, period) `WHERE is_primary`.
- **Not enforced:** that a current employee has *at least* one primary job. The application must set one on hire.

Index: `idx_assignments_outlet (outlet_id, valid_from)`.

View `employee_current_assignment`: `employee_id, outlet_id, position_id, is_primary, valid_from` for every job held today. One row per job.

Down drops the view, then the table.

## 00009 · `sales.tax_rates`

Tax rates with validity periods, so a rate change doesn't alter old sales.

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| code | text | required, e.g. `VAT` |
| name | text | required |
| rate | numeric(7,4) | required, ≥ 0; `0.1100` = 11% |
| effective_from | date | required |
| effective_to | date | ≥ `effective_from` if set |

Unique: `(code, effective_from)`.

## 00010 · `inventory.units`

Units of measure and their conversion to a base unit per dimension.

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| code | text | required, unique; e.g. `g`, `kg`, `ml`, `l`, `pcs` |
| name | text | required |
| dimension | text | required; one of `mass`, `volume`, `count` |
| to_base | numeric(18,6) | required, > 0; e.g. g = 1, kg = 1000 |
| is_active | boolean | required, default `true` |

An inactive unit stays on the items that already use it (history), but the backend refuses it for a new item or an item that changes to it. Once any item uses a unit, the backend also refuses to change its `dimension` or `to_base` (the items' stock is counted in it); add a new unit instead.

## 00011 · `inventory.item_categories`

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| code | text | required, unique; e.g. `BRD`, `FLR`. The backend stores it in upper case. |
| name | text | required, unique |
| is_active | boolean | required, default `true` |

Like units: an inactive category stays on the items that already have it, but the backend refuses it for a new item or an item that changes to it.

## 00012 · `inventory.suppliers`

May move to a `purchasing` schema in the purchasing phase.

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| code | text | required, unique; e.g. `TPG`. The backend stores it in upper case. |
| name | text | required |
| phone | text | |
| email | text | |
| address | text | |
| contact_name | text | the PIC (person in charge) at the supplier |
| contact_phone | text | the PIC's phone; `phone` is the company's |
| notes | text | free text |
| is_active | boolean | required, default `true` |

A supplier linked to items (`supplier_items`, 00028) can't be deleted; make it inactive instead. An inactive supplier stays on the items already linked to it, but the backend refuses it for new links.

## 00013 · `inventory.items`

Everything stocked or sold: raw materials, semi-finished goods, finished goods, packaging.

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| sku | text | required, unique |
| name | text | required |
| item_type | text | required; one of `raw_material`, `semi_finished`, `finished_good`, `packaging` |
| category_id | bigint | FK → `inventory.item_categories(id)` |
| base_unit_id | bigint | required, FK → `inventory.units(id)`; all stock is counted in this unit |
| is_sellable | boolean | required, default `false` |
| selling_price | numeric(18,2) | ≥ 0; **required when `is_sellable`** |
| tax_rate_code | text | matched to `sales.tax_rates.code` at sale time |
| shelf_life_days | integer | |
| reorder_level | numeric(18,4) | |
| is_active | boolean | required, default `true` |
| created_at | timestamptz | required, default `now()` |
| updated_at | timestamptz | required, default `now()` |

Indexes: `idx_items_type (item_type) WHERE is_active`, `idx_items_category (category_id)`, `idx_items_base_unit (base_unit_id)`. The last two serve "items in this category / with this unit" and the check PostgreSQL runs before deleting a category or a unit.

The backend refuses to change `base_unit_id` once stock movements, recipes (as output or ingredient) or sale lines refer to the item, because their quantities are in that unit.

## 00014 · `inventory.recipes`

Bill of materials header. Versioned per output item.

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| output_item_id | bigint | required, FK → `inventory.items(id)` |
| version | integer | required, default `1` |
| yield_qty | numeric(18,4) | required, > 0; output per batch in the output item's base unit |
| notes | text | |
| is_active | boolean | required, default `true` |
| created_at | timestamptz | required, default `now()` |

Unique: `(output_item_id, version)`.

## 00015 · `inventory.recipe_lines`

Ingredients of a recipe.

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| recipe_id | bigint | required, FK → `inventory.recipes(id)`; a recipe with lines can't be deleted |
| input_item_id | bigint | required, FK → `inventory.items(id)` |
| qty | numeric(18,4) | required, > 0; per batch, in the input item's base unit |

Unique: `(recipe_id, input_item_id)`. Index: `idx_recipe_lines_input (input_item_id)`.

## 00016 · `inventory.stock_movements`

Append-only stock ledger. **Never UPDATE or DELETE rows**; corrections are new rows. The backend enforces this (its stock repository only inserts); there is no database trigger.

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| outlet_id | bigint | required, FK → `org.outlets(id)` |
| item_id | bigint | required, FK → `inventory.items(id)` |
| movement_type | text | required; one of `purchase`, `production_in`, `production_out`, `sale`, `sale_return`, `waste`, `adjustment`, `transfer_in`, `transfer_out` |
| qty_change | numeric(18,4) | required, ≠ 0; signed, in base unit |
| unit_cost | numeric(18,4) | cost per base unit, if known |
| expiry_date | date | |
| reference_type | text | e.g. `sale`, `refund`, `purchase_order` |
| reference_id | bigint | id in the referenced table (not a foreign key) |
| note | text | |
| created_by | bigint | FK → `auth.users(id)` |
| created_at | timestamptz | required, default `now()` |

Indexes: `idx_stock_mov_lookup (outlet_id, item_id, created_at)`, `idx_stock_mov_ref (reference_type, reference_id)`, `idx_stock_mov_item (item_id)`. The last serves "has this item ever moved?" (the backend's in-use check) and the check PostgreSQL runs before deleting an item; `idx_stock_mov_lookup` starts with `outlet_id`, so it can't.

Stock on hand is calculated by the backend, with `sum(qty_change)` grouped by outlet and item (query in the migration's comment). There is no view.

## 00017 · `sales.customers`

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| name | text | required |
| phone | text | unique; the API stores it without separators (`081234567890`), so the index catches the same number typed differently |
| email | text | |
| birth_date | date | |
| loyalty_points | integer | required, default `0`, ≥ 0 |
| notes | text | |
| created_at | timestamptz | required, default `now()` |
| updated_at | timestamptz | required, default `now()` |

## 00018 · `sales.sales`

Sale header (one receipt).

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| client_uuid | uuid | required, unique; generated by the POS device so offline sync can't create duplicates |
| outlet_id | bigint | required, FK → `org.outlets(id)` |
| receipt_no | text | required |
| customer_id | bigint | FK → `sales.customers(id)`; NULL for walk-in customers |
| cashier_id | bigint | required, FK → `auth.users(id)` |
| status | text | required, default `completed`; one of `open`, `completed`, `void`, `partially_refunded`, `refunded`. The backend sets the refund values when a refund is completed (see 00023). |
| subtotal | numeric(18,2) | required, ≥ 0 |
| discount_total | numeric(18,2) | required, default `0`, ≥ 0 |
| tax_total | numeric(18,2) | required, default `0`, ≥ 0 |
| grand_total | numeric(18,2) | required, ≥ 0 |
| sold_at | timestamptz | required; device time of sale |
| synced_at | timestamptz | required, default `now()`; server receive time |

Unique: `(outlet_id, receipt_no)`. Indexes: `idx_sales_outlet_date (outlet_id, sold_at)`, `idx_sales_customer (customer_id)` for rows with a customer.

The backend calculates all totals (subtotal, discount, tax, grand total, rounding) and checks that they match the lines and that payments cover the grand total. The database does not recalculate or cross-check them.

## 00019 · `sales.sale_lines`

Items on a receipt. Price and tax are snapshots, so later price changes don't rewrite history.

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| sale_id | bigint | required, FK → `sales.sales(id)`; a sale with lines can't be deleted |
| item_id | bigint | required, FK → `inventory.items(id)` |
| qty | numeric(18,4) | required, > 0 |
| unit_price | numeric(18,2) | required, ≥ 0 |
| discount | numeric(18,2) | required, default `0`, ≥ 0 |
| tax_rate | numeric(7,4) | required, default `0`, ≥ 0 |
| tax_amount | numeric(18,2) | required, default `0`, ≥ 0 |
| line_total | numeric(18,2) | required, ≥ 0 |

Indexes: `idx_sale_lines_sale (sale_id)`, `idx_sale_lines_item (item_id)`. Cancel a sale with `sales.status` (`void`); don't delete it. Refunds go through `sales.refunds` and `sales.refund_lines` (00023, 00024).

## 00020 · `sales.payments`

Payments for a sale. A sale can have several (e.g. part cash, part QRIS).

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| sale_id | bigint | required, FK → `sales.sales(id)`; a sale with payments can't be deleted |
| method | text | required; one of `cash`, `card`, `qris`, `ewallet`, `transfer` |
| amount | numeric(18,2) | required, > 0 |
| reference | text | gateway or terminal reference |
| paid_at | timestamptz | required, default `now()` |

Index: `idx_payments_sale (sale_id)`.

## 00021 · `auth.user_roles`

Which roles each user holds. A user gets the permissions of all their roles combined, minus or plus their own overrides in `auth.user_permissions` (00027). Roles apply to all outlets.

| Column | Type | Rules |
|---|---|---|
| user_id | bigint | required, FK → `auth.users(id)`; a user with roles can't be deleted |
| role_id | bigint | required, FK → `auth.roles(id)` |
| granted_by | bigint | FK → `auth.users(id)` |
| granted_at | timestamptz | required, default `now()` |

Primary key: `(user_id, role_id)`. Index: `idx_user_roles_role (role_id)`.

## 00022 · `auth.sessions`

One row per login (device/browser), backing the refresh token. The refresh token itself is only in the client's HttpOnly cookie; the table stores its SHA-256 hash, so a database leak doesn't hand out working tokens. Logout sets `revoked_at`. The backend decides whether a session is still valid (not revoked, `expires_at` in the future, user and employee still active); the database only stores the values.

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity; also the `sid` claim in the access token |
| user_id | bigint | required, FK → `auth.users(id)`; a user with sessions can't be deleted |
| token_hash | text | required, unique; hex SHA-256 of the refresh token |
| user_agent | text | browser/device that logged in, truncated to 512 characters by the backend |
| ip_address | inet | client IP at login |
| created_at | timestamptz | required, default `now()`; login time |
| expires_at | timestamptz | required; login time + `REFRESH_TOKEN_TTL` (7 days) |
| revoked_at | timestamptz | set on logout; NULL while active |

Index: `idx_sessions_user (user_id)`, e.g. for "log out all devices". `token_hash` is indexed by its unique constraint.

## 00023 · `sales.refunds`

One row per refund request on a sale. A refund can cover the whole receipt or only some lines and quantities (see `refund_lines`). Approval is recorded on the row.

Flow (two steps, enforced by the backend):

```
pending ──approve──▶ approved ──cashier pays back──▶ completed
   │  └──reject───▶ rejected
   └─────┴──cancel──▶ cancelled   (from pending or approved)
```

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| sale_id | bigint | required, FK → `sales.sales(id)` |
| status | text | required, default `pending`; one of `pending`, `approved`, `rejected`, `completed`, `cancelled` |
| reason | text | required; why the customer wants a refund |
| refund_total | numeric(18,2) | required, > 0; computed by the backend from the lines |
| refund_method | text | required; one of `cash`, `card`, `qris`, `ewallet`, `transfer` |
| reference | text | gateway or terminal reference for non-cash refunds |
| requested_by | bigint | required, FK → `auth.users(id)` |
| requested_at | timestamptz | required, default `now()` |
| decided_by | bigint | FK → `auth.users(id)`; approver or rejecter |
| decided_at | timestamptz | set together with `decided_by` |
| decision_note | text | e.g. rejection reason |
| completed_by | bigint | FK → `auth.users(id)`; cashier who paid the money back |
| completed_at | timestamptz | set together with `completed_by` |
| cancelled_by | bigint | FK → `auth.users(id)` |
| cancelled_at | timestamptz | set together with `cancelled_by` |

The database only checks that each step's user and time are set together. The backend enforces everything else:
- Allowed status changes (the flow above), and that each step's columns are filled when its status is set.
- Who may approve or reject: role, the approver works at the sale's outlet (`org.employee_assignments`), and the approver is not the requester.
- Completing a refund in one transaction: status `completed`, a `sale_return` row in `inventory.stock_movements` (+qty, `reference_type` `refund`) for each line with `restock`, and `sales.sales.status` set to `partially_refunded` or `refunded`.

Indexes: `idx_refunds_sale (sale_id)`, `idx_refunds_pending (requested_at) WHERE status = 'pending'` for the approval queue.

## 00024 · `sales.refund_lines`

Which sale lines a refund covers and how many of each.

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| refund_id | bigint | required, FK → `sales.refunds(id)`; a refund with lines can't be deleted |
| sale_line_id | bigint | required, FK → `sales.sale_lines(id)` |
| qty | numeric(18,4) | required, > 0 |
| amount | numeric(18,2) | required, ≥ 0; money returned for this line |
| restock | boolean | required, default `false`; `true` puts the goods back into stock |

Unique: `(refund_id, sale_line_id)`. Index: `idx_refund_lines_sale_line (sale_line_id)`.

The backend checks that, per sale line, the quantity in refunds that are not `rejected` or `cancelled` doesn't exceed `sale_lines.qty`. To stop two concurrent requests from both passing that check, lock the sale first (`SELECT ... FROM sales.sales WHERE id = $1 FOR UPDATE`) in the same transaction.

## 00025 · `auth.permissions`

Catalog of everything that can be granted: one row per resource and action, e.g. `outlets` + `create`. The resource names come from the Go code that checks them, so `cmd/seed` inserts these rows from `auth.Resources` × `auth.Actions` in Go; there is no admin screen for adding them. Managing permissions is not a row here: it belongs only to the `super_admin` role (which may also do everything else), so no role or user override can grant it.

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| resource | text | required; e.g. `outlets`, `positions`, `employees` |
| action | text | required; one of `create`, `read`, `update`, `delete` |
| description | text | shown in the admin screen |

Unique: `(resource, action)`, which also indexes lookups by resource.

## 00026 · `auth.role_permissions`

Permissions of each role. A row means allowed; no row means not allowed.

| Column | Type | Rules |
|---|---|---|
| role_id | bigint | required, FK → `auth.roles(id)`; a role with permissions can't be deleted |
| permission_id | bigint | required, FK → `auth.permissions(id)` |
| granted_by | bigint | FK → `auth.users(id)` |
| granted_at | timestamptz | required, default `now()` |

Primary key: `(role_id, permission_id)`. Index: `idx_role_permissions_permission (permission_id)`.

## 00027 · `auth.user_permissions`

Per-user overrides of what the user's roles give. `allow` adds a permission (Lucky is in `staff` but may also create outlets); `deny` removes one (Lucky is in `manager` but may not delete outlets). No row means "use the roles".

| Column | Type | Rules |
|---|---|---|
| user_id | bigint | required, FK → `auth.users(id)` |
| permission_id | bigint | required, FK → `auth.permissions(id)` |
| effect | text | required; one of `allow`, `deny` |
| granted_by | bigint | FK → `auth.users(id)` |
| granted_at | timestamptz | required, default `now()` |

Primary key: `(user_id, permission_id)`, so a user has at most one override per permission. Index: `idx_user_permissions_permission (permission_id)`.

How the backend decides whether a user may do `resource` + `action` (default is no):

0. A user with the `super_admin` role may do everything.
1. If the user has a row in `user_permissions` for it, its `effect` decides.
2. Otherwise, allowed if any of the user's roles has it in `role_permissions`.
3. Otherwise, denied.

At login and refresh the backend reads the whole list for the user with this query (`Repository.PermissionCodes`) and puts it in the access token, so a change applies at the user's next refresh (at most 15 minutes):

```sql
SELECT p.resource, p.action
FROM auth.permissions p
LEFT JOIN auth.user_permissions up ON up.permission_id = p.id AND up.user_id = $1
WHERE up.effect = 'allow'
   OR (up.effect IS NULL AND EXISTS (
        SELECT 1 FROM auth.role_permissions rp
        JOIN auth.user_roles ur ON ur.role_id = rp.role_id
        WHERE ur.user_id = $1 AND rp.permission_id = p.id));
```

## 00028 · `inventory.supplier_items`

Which suppliers the bakery can buy each item from. This is a catalog, not purchase history: what was actually bought, when and at what price will come from purchase orders and goods receipts in the purchasing phase.

| Column | Type | Rules |
|---|---|---|
| id | bigint | PK, identity |
| supplier_id | bigint | required, FK → `inventory.suppliers(id)`; a supplier with links can't be deleted |
| item_id | bigint | required, FK → `inventory.items(id)` |
| supplier_sku | text | "Supplier's item code": the supplier's own number for the item, e.g. from their price list (`BGS-1001`); typed in, not built from our codes |
| is_preferred | boolean | required, default `false`; the item's main supplier |
| note | text | |
| created_by | bigint | FK → `auth.users(id)` |
| created_at | timestamptz | required, default `now()` |

Unique: `(supplier_id, item_id)`, which also serves "items of supplier X". Indexes: `idx_supplier_items_item (item_id)`; `uq_supplier_items_preferred (item_id) WHERE is_preferred`, so an item has at most one main supplier.

The backend:
- only links active suppliers; a link to a supplier made inactive later stays;
- unmarks the old main supplier in the same transaction when another becomes main (it locks the item row first);
- deletes an item's links together with the item, in one transaction, when an unused item is deleted.

---

## Running

From `bakery-golang`, with Postgres running. goose reads `GOOSE_DRIVER`, `GOOSE_DBSTRING` and `GOOSE_MIGRATION_DIR` from `bakery-golang/.env` (not committed; create it once with `copy .env.example .env`).

```cmd
goose env
goose status
goose up
goose down
```
