CREATE UNIQUE INDEX IF NOT EXISTS one_active
    ON submissions (student_id, period_id)
    WHERE status = 'QUEUED';

CREATE UNIQUE INDEX IF NOT EXISTS one_success
    ON submissions (student_id, period_id)
    WHERE status = 'SUCCESS';

CREATE INDEX IF NOT EXISTS idx_outbox_unpublished
    ON outbox (created_at)
    WHERE published_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_classes_period_faculty
    ON classes (period_id, faculty_id);

CREATE INDEX IF NOT EXISTS idx_submissions_student_period
    ON submissions (student_id, period_id);