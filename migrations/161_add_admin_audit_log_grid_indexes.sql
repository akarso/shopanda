-- PR-1918i: the audit log grid filters by result ("errors only") and by
-- admin, newest first. Errors are a small share of the log, so a partial
-- index on created_at serves the errors-only page and its count without
-- reading every success. The admin filter matches admin ids through the
-- customers table, then reads that admin's entries newest first.
--
-- Same CONCURRENTLY caveat as 073_add_search_index_runs_started_at_index.sql:
-- migrations run inside a transaction here, so each build takes a
-- ShareLock on admin_audit_log, blocking writes (and so audited admin
-- actions) while it runs. For a large log, create these by hand with
-- CONCURRENTLY during a maintenance window first; IF NOT EXISTS then skips
-- them here.
CREATE INDEX IF NOT EXISTS idx_admin_audit_log_errors ON admin_audit_log (created_at DESC) WHERE result = 'error';
CREATE INDEX IF NOT EXISTS idx_admin_audit_log_admin ON admin_audit_log (admin_id, created_at DESC);
