-- Enterprise 4-tier RBAC (owner/admin/operator/viewer), workspace invitations,
-- operator token revocation versioning, and isolated sandbox TTL/quota metadata.

ALTER TABLE workspaces
    ADD COLUMN IF NOT EXISTS is_sandbox BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_workspaces_sandbox_expires
    ON workspaces (is_sandbox, expires_at)
    WHERE is_sandbox = TRUE;

ALTER TABLE operators
    ADD COLUMN IF NOT EXISTS token_version INT NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS must_change_password BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE operators DROP CONSTRAINT IF EXISTS operators_role_check;
ALTER TABLE operators
    ADD CONSTRAINT operators_role_check CHECK (role IN ('owner', 'admin', 'operator', 'viewer'));

ALTER TABLE operator_workspaces DROP CONSTRAINT IF EXISTS operator_workspaces_role_check;
ALTER TABLE operator_workspaces
    ADD CONSTRAINT operator_workspaces_role_check CHECK (role IN ('owner', 'admin', 'operator', 'viewer'));

CREATE TABLE IF NOT EXISTS workspace_invitations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    role TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'operator', 'viewer')),
    note TEXT NOT NULL DEFAULT '',
    max_uses INT NOT NULL DEFAULT 1 CHECK (max_uses >= 0),
    used_count INT NOT NULL DEFAULT 0,
    created_by UUID REFERENCES operators(id) ON DELETE SET NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_workspace_invitations_ws
    ON workspace_invitations (workspace_id, created_at DESC);
