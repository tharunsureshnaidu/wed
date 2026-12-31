-- Update official customer support email and phone in app_settings
-- (single source of truth served dynamically by GET /api/v1/support).
INSERT INTO app_settings (key, value, description, is_public, updated_at) VALUES
    ('support.email', 'apnavenues@gmail.com', 'Helpline email address shown in the app', TRUE, CURRENT_TIMESTAMP),
    ('support.phone', '+918858072169',        'Helpline phone number shown in the app', TRUE, CURRENT_TIMESTAMP)
ON CONFLICT (key) DO UPDATE
    SET value      = EXCLUDED.value,
        is_public  = TRUE,
        updated_at = CURRENT_TIMESTAMP;
