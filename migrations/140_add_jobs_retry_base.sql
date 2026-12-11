-- Phase 19 PR-1945 (F31, decision D14): job attempt numbers never go down.
-- Retry (admin) and ReplaceFailed (invoice e-mail heal) used to reset
-- attempts to 0, so a stale worker's Complete/Fail could match a new claim
-- with the same attempt number. They now keep attempts and set retry_base to
-- it; the job's limit counts from there (attempts >= retry_base + max_retries
-- is the last try). Existing rows start at 0, which is the old behaviour.

ALTER TABLE jobs
    ADD COLUMN retry_base INT NOT NULL DEFAULT 0
        CHECK (retry_base >= 0);
