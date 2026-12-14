-- +goose Up
-- Which sale lines a refund covers, and how many of each.
-- The backend checks that, per sale line, the qty in refunds that are not
-- rejected or cancelled does not exceed sales.sale_lines.qty, and computes
-- amount and sales.refunds.refund_total. The database only rejects bad shapes.
-- No ON DELETE CASCADE: a refund that has lines cannot be deleted.
CREATE TABLE sales.refund_lines (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    refund_id     bigint NOT NULL REFERENCES sales.refunds(id),
    sale_line_id  bigint NOT NULL REFERENCES sales.sale_lines(id),
    qty           numeric(18,4) NOT NULL CHECK (qty > 0),
    amount        numeric(18,2) NOT NULL CHECK (amount >= 0),  -- money returned for this line
    restock       boolean NOT NULL DEFAULT false,              -- true = goods go back into stock
    UNIQUE (refund_id, sale_line_id)
);
-- "How much of this sale line is already refunded?"
-- (refund_id is covered by the UNIQUE constraint above.)
CREATE INDEX idx_refund_lines_sale_line ON sales.refund_lines(sale_line_id);
-- +goose Down
DROP TABLE IF EXISTS sales.refund_lines;
