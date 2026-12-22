-- +goose Up
-- Permissions of each role (shown as a "Group" in the app), e.g. staff may
-- read outlets and employees. A row means "allowed"; no row means not allowed.
-- A user gets every permission of every role they hold (auth.user_roles),
-- unless auth.user_permissions (00027) overrides it for that user.
-- No ON DELETE CASCADE: remove a role's permissions before deleting the role.
CREATE TABLE auth.role_permissions (
    role_id        bigint NOT NULL REFERENCES auth.roles(id),
    permission_id  bigint NOT NULL REFERENCES auth.permissions(id),
    granted_by     bigint REFERENCES auth.users(id),
    granted_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (role_id, permission_id)
);
-- "Which roles have permission X?" The primary key already covers
-- "what permissions does role Y have?".
CREATE INDEX idx_role_permissions_permission ON auth.role_permissions(permission_id);
-- +goose Down
DROP TABLE IF EXISTS auth.role_permissions;
