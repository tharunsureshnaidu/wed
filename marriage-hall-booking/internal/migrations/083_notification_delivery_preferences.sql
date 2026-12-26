-- Delivery tracking metadata and per-user channel preferences.
--
-- Keeps 'SENT' strictly reserved for notifications accepted by a real provider:
-- development mock runs land in 'MOCKED' and disabled/unconfigured/opted-out
-- channels land in 'SKIPPED'. Neither is ever misreported as delivered.

ALTER TABLE notifications DROP CONSTRAINT IF EXISTS notifications_status_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_status_check
    CHECK (status IN ('PENDING', 'SENT', 'MOCKED', 'SKIPPED', 'ACKED', 'FAILED', 'CANCELLED', 'DECLINED'));

ALTER TABLE notifications ADD COLUMN IF NOT EXISTS provider VARCHAR(40);
ALTER TABLE notifications ADD COLUMN IF NOT EXISTS delivery_status VARCHAR(20) NOT NULL DEFAULT 'PENDING';
ALTER TABLE notifications DROP CONSTRAINT IF EXISTS notifications_delivery_status_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_delivery_status_check
    CHECK (delivery_status IN ('PENDING', 'DELIVERED', 'MOCKED', 'SKIPPED', 'FAILED'));
ALTER TABLE notifications ADD COLUMN IF NOT EXISTS external_message_id VARCHAR(255);
ALTER TABLE notifications ADD COLUMN IF NOT EXISTS last_attempted_at TIMESTAMPTZ;

UPDATE notifications
   SET delivery_status = CASE
       WHEN status IN ('SENT', 'ACKED', 'DECLINED') THEN 'DELIVERED'
       WHEN status = 'FAILED' THEN 'FAILED'
       ELSE 'PENDING'
   END
 WHERE delivery_status = 'PENDING'
   AND status IN ('SENT', 'ACKED', 'DECLINED', 'FAILED');

CREATE INDEX IF NOT EXISTS idx_notifications_delivery_status
    ON notifications (delivery_status, created_at DESC);

CREATE TABLE IF NOT EXISTS notification_preferences (
    user_id BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    email_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    sms_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    whatsapp_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    push_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    geo_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO notification_preferences (user_id, geo_enabled)
SELECT id, geo_notifications_enabled
  FROM user_profiles
 WHERE is_deleted = FALSE
ON CONFLICT (user_id) DO NOTHING;
