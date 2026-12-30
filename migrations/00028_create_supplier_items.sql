-- +goose Up
-- Which suppliers the bakery can buy each item from (a catalog, not purchase
-- history: what was actually bought, when and at what price will come from
-- purchase orders / goods receipts in the purchasing phase).
-- No ON DELETE CASCADE: a supplier linked to items can't be deleted (make it
-- inactive instead). When an unused item is deleted, the backend deletes its
-- links first in the same transaction.
CREATE TABLE inventory.supplier_items (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    supplier_id   bigint NOT NULL REFERENCES inventory.suppliers(id),
    item_id       bigint NOT NULL REFERENCES inventory.items(id),
    supplier_sku  text,                                      -- the supplier's own code for the item
    is_preferred  boolean NOT NULL DEFAULT false,            -- the item's main supplier
    note          text,
    created_by    bigint REFERENCES auth.users(id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (supplier_id, item_id)                            -- also serves "items of supplier X"
);
-- "Suppliers of item Y", and the check PostgreSQL runs before deleting an item.
CREATE INDEX idx_supplier_items_item ON inventory.supplier_items(item_id);
-- At most one main supplier per item.
CREATE UNIQUE INDEX uq_supplier_items_preferred ON inventory.supplier_items(item_id) WHERE is_preferred;

-- +goose Down
DROP TABLE IF EXISTS inventory.supplier_items;
