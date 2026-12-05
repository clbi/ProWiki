-- +goose Up
-- Superadmin: a global role above admin that alone changes system settings
-- (sign-in, email, AI). Existing admins become superadmins so nobody loses
-- access they had.
ALTER TABLE users DROP CONSTRAINT users_global_role_check;
ALTER TABLE users ADD CONSTRAINT users_global_role_check CHECK (global_role IN ('superadmin', 'admin', 'member', 'guest'));
UPDATE users SET global_role = 'superadmin' WHERE global_role = 'admin';

-- +goose Down
UPDATE users SET global_role = 'admin' WHERE global_role = 'superadmin';
ALTER TABLE users DROP CONSTRAINT users_global_role_check;
ALTER TABLE users ADD CONSTRAINT users_global_role_check CHECK (global_role IN ('admin', 'member', 'guest'));
