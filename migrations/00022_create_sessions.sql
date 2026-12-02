-- +goose Up
-- One row per login (device/browser). The refresh token lives in an HttpOnly
-- cookie; only its SHA-256 hash is stored here, never the token itself.
-- Logout sets revoked_at. Expiry and revocation are checked in Go.
-- No ON DELETE CASCADE: users are deactivated, not deleted.
CREATE TABLE auth.sessions (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id     bigint NOT NULL REFERENCES auth.users(id),
    token_hash  text NOT NULL UNIQUE,
    user_agent  text,
    ip_address  inet,
    created_at  timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz NOT NULL,
    revoked_at  timestamptz
);
-- "Sessions of user X", e.g. to log a user out of every device.
-- token_hash is already indexed by its UNIQUE constraint.
CREATE INDEX idx_sessions_user ON auth.sessions(user_id);

-- +goose Down
DROP TABLE IF EXISTS auth.sessions;
