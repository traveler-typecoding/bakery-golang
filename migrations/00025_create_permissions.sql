-- +goose Up
-- Catalog of everything that can be granted: one row per (resource, action),
-- e.g. (outlets, create), (positions, read). The list of resources comes from
-- the Go code that checks them (auth.Resources), so cmd/seed inserts these rows.
-- Granted to roles in auth.role_permissions (00026) and to single users in
-- auth.user_permissions (00027). Permission checks happen in Go, not here.
-- The super_admin role (root) may do everything without any rows. Managing
-- permissions is reserved for it and is not a row in this table, so it can
-- never be granted through these tables.
CREATE TABLE auth.permissions (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    resource     text NOT NULL,            -- outlets, positions, employees, ...
    action       text NOT NULL CHECK (action IN ('create', 'read', 'update', 'delete')),
    description  text,
    UNIQUE (resource, action)
);
-- +goose Down
DROP TABLE IF EXISTS auth.permissions;
