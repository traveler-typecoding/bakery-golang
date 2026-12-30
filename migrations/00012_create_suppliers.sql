-- +goose Up
-- Lives in inventory until the purchasing phase; may move to a purchasing schema then.
-- phone/email/address are the company's; contact_* is the one PIC (person in charge).
CREATE TABLE inventory.suppliers (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    code           text NOT NULL UNIQUE,                     -- e.g. TPG, BOGASARI; upper case
    name           text NOT NULL,
    phone          text,
    email          text,
    address        text,
    contact_name   text,
    contact_phone  text,
    notes          text,
    is_active      boolean NOT NULL DEFAULT true
);

-- +goose Down
DROP TABLE IF EXISTS inventory.suppliers;
