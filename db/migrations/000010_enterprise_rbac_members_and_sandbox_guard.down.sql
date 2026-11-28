DROP TABLE IF EXISTS workspace_invitations;

UPDATE operator_workspaces SET role = 'admin' WHERE role = 'owner';
UPDATE operators SET role = 'admin' WHERE role = 'owner';

ALTER TABLE operator_workspaces DROP CONSTRAINT IF EXISTS operator_workspaces_role_check;
ALTER TABLE operator_workspaces
    ADD CONSTRAINT operator_workspaces_role_check CHECK (role IN ('admin', 'operator', 'viewer'));

ALTER TABLE operators DROP CONSTRAINT IF EXISTS operators_role_check;
ALTER TABLE operators
    ADD CONSTRAINT operators_role_check CHECK (role IN ('admin', 'operator', 'viewer'));

ALTER TABLE operators
    DROP COLUMN IF EXISTS must_change_password,
    DROP COLUMN IF EXISTS token_version;

DROP INDEX IF EXISTS idx_workspaces_sandbox_expires;
ALTER TABLE workspaces
    DROP COLUMN IF EXISTS expires_at,
    DROP COLUMN IF EXISTS is_sandbox;
