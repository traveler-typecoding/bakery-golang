-- +goose Up
-- Inactive units stay on the items that already use them (history), but the
-- backend refuses them for new or changed items.
CREATE TABLE inventory.units (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    code       text NOT NULL UNIQUE,                         -- g, kg, ml, l, pcs
    name       text NOT NULL,
    dimension  text NOT NULL CHECK (dimension IN ('mass','volume','count')),
    to_base    numeric(18,6) NOT NULL CHECK (to_base > 0),   -- g=1, kg=1000, ml=1, l=1000, pcs=1
    is_active  boolean NOT NULL DEFAULT true
);

-- +goose Down
DROP TABLE IF EXISTS inventory.units;
