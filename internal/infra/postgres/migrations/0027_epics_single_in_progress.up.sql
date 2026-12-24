-- 0027_epics_single_in_progress: enforce governance rule G-1 at the schema
-- level (defence-in-depth for the application-layer count-then-save guard).
-- A partial unique index permits at most one in_progress epic per workspace;
-- concurrent Starts that race past the application check now collide on this
-- index, and the adapter maps the unique violation to kanban.ErrEpicInProgress.
CREATE UNIQUE INDEX IF NOT EXISTS uq_kb_epics_one_in_progress
    ON kb_epics (workspace_id)
    WHERE status = 'in_progress';
