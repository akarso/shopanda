-- Phase 19 PR-1938: plugin default permissions are applied once.
-- Each serve start grants plugin defaults (role, permission). This table
-- records the pairs already applied, so a default an admin later revoked is
-- not granted again on the next start. Starts empty: on the first start after
-- this migration, a default that is currently missing is granted once and
-- recorded (same as before); from then on a revoke stays revoked.

CREATE TABLE role_permission_defaults_applied (
    role       TEXT        NOT NULL,
    permission TEXT        NOT NULL,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (role, permission)
);
