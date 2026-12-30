-- +goose Up
-- Inactive categories stay on the items that already use them (history), but
-- the backend refuses them for new or changed items.
CREATE TABLE inventory.item_categories (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    code       text NOT NULL UNIQUE,                         -- e.g. BRD, FLR; upper case
    name       text NOT NULL UNIQUE,
    is_active  boolean NOT NULL DEFAULT true
);

-- +goose Down
DROP TABLE IF EXISTS inventory.item_categories;
