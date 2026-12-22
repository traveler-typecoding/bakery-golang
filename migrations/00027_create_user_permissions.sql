-- +goose Up
-- Per-user overrides of the permissions that come from the user's roles.
-- effect 'allow' grants a permission the roles don't give
-- (Lucky is in staff but may also create outlets); effect 'deny' takes away one
-- they do give. No row means "use the roles". The Go backend resolves it:
--   user row exists -> its effect wins; else allowed if any role has it.
-- No ON DELETE CASCADE: users are deactivated, not deleted.
CREATE TABLE auth.user_permissions (
    user_id        bigint NOT NULL REFERENCES auth.users(id),
    permission_id  bigint NOT NULL REFERENCES auth.permissions(id),
    effect         text NOT NULL CHECK (effect IN ('allow', 'deny')),
    granted_by     bigint REFERENCES auth.users(id),
    granted_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, permission_id)
);
-- "Which users have an override for permission X?" The primary key already
-- covers "what overrides does user Y have?".
CREATE INDEX idx_user_permissions_permission ON auth.user_permissions(permission_id);
-- +goose Down
DROP TABLE IF EXISTS auth.user_permissions;
