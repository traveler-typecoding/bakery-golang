-- +goose Up
-- One row per refund request on a sale. A refund can cover the whole receipt
-- or only some lines/quantities; which lines is in sales.refund_lines (00024).
--
-- Two-step flow, enforced by the backend, not here:
--   pending  --approve--> approved --cashier pays back--> completed
--   pending  --reject---> rejected
--   pending / approved --cancel--> cancelled
-- Who may approve (roles, same outlet as the sale, not the requester) and
-- how much may be refunded per line are checked in Go. Completing a refund
-- (status, stock_movements 'sale_return' rows, sales.status) happens in one
-- transaction in Go.
-- No ON DELETE CASCADE: a refund with lines cannot be deleted; cancel it instead.
CREATE TABLE sales.refunds (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    sale_id        bigint NOT NULL REFERENCES sales.sales(id),
    status         text NOT NULL DEFAULT 'pending'
                   CHECK (status IN ('pending','approved','rejected','completed','cancelled')),
    reason         text NOT NULL,                     -- why the customer wants a refund
    refund_total   numeric(18,2) NOT NULL CHECK (refund_total > 0),
    refund_method  text NOT NULL
                   CHECK (refund_method IN ('cash','card','qris','ewallet','transfer')),
    reference      text,                              -- gateway/terminal reference for non-cash refunds
    requested_by   bigint NOT NULL REFERENCES auth.users(id),
    requested_at   timestamptz NOT NULL DEFAULT now(),
    decided_by     bigint REFERENCES auth.users(id),  -- approver or rejecter
    decided_at     timestamptz,
    decision_note  text,                              -- e.g. rejection reason
    completed_by   bigint REFERENCES auth.users(id),  -- cashier who paid the money back
    completed_at   timestamptz,
    cancelled_by   bigint REFERENCES auth.users(id),
    cancelled_at   timestamptz,
    -- "Who" and "when" of each step are set together or not at all.
    CHECK ((decided_by IS NULL) = (decided_at IS NULL)),
    CHECK ((completed_by IS NULL) = (completed_at IS NULL)),
    CHECK ((cancelled_by IS NULL) = (cancelled_at IS NULL))
);
-- Refunds of one receipt.
CREATE INDEX idx_refunds_sale ON sales.refunds(sale_id);
-- The approver's queue: refunds waiting for a decision.
CREATE INDEX idx_refunds_pending ON sales.refunds(requested_at) WHERE status = 'pending';
-- +goose Down
DROP TABLE IF EXISTS sales.refunds;
