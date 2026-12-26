-- Enforce one active feedback submission per authenticated user atomically,
-- preventing concurrent POST /api/v1/feedback races from bypassing the duplicate check.
-- Null (anonymous) or soft-deleted rows remain excluded.

-- Soft-delete older duplicate active rows per user (keeping the latest) so
-- existing databases with legacy duplicates can create the unique index cleanly.
WITH ranked AS (
    SELECT id,
           ROW_NUMBER() OVER (
               PARTITION BY user_id
               ORDER BY created_at DESC NULLS LAST, id DESC
           ) AS rn
    FROM app_feedback
    WHERE user_id IS NOT NULL AND is_deleted = FALSE
)
UPDATE app_feedback f
SET is_deleted = TRUE,
    updated_at = CURRENT_TIMESTAMP
FROM ranked r
WHERE f.id = r.id
  AND r.rn > 1;

CREATE UNIQUE INDEX IF NOT EXISTS uq_app_feedback_live_user
    ON app_feedback (user_id)
    WHERE user_id IS NOT NULL AND is_deleted = FALSE;
