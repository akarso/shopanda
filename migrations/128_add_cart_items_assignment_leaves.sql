-- Phase 12 PR-1096: one choice per ticket on an exploded kit line.
-- Empty string means the line has no per-ticket map. JSON object keys
-- are leaf product ids. A stored value is {"deferred":true} or
-- {"parent_unit_id":"..."}. An invalid pair may retain both fields
-- until RejectLeafAssignmentSet.

ALTER TABLE cart_items ADD COLUMN assignment_leaves TEXT NOT NULL DEFAULT '';
