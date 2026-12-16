-- Enforce one active feedback submission per authenticated user atomically,
-- preventing concurrent POST /api/v1/feedback races from bypassing the duplicate check.
-- Null (anonymous) or soft-deleted rows remain excluded.
CREATE UNIQUE INDEX IF NOT EXISTS uq_app_feedback_live_user
    ON app_feedback (user_id)
    WHERE user_id IS NOT NULL AND is_deleted = FALSE;
