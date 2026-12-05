-- 073_google_oauth.sql
-- Support Google OAuth 2.0 / OpenID Connect sign-in.
-- Allows password_hash to be nullable for OAuth-created users, and adds auth_provider and google_id.

ALTER TABLE users ALTER COLUMN password_hash DROP NOT NULL;

ALTER TABLE users ADD COLUMN IF NOT EXISTS auth_provider VARCHAR(50) DEFAULT 'LOCAL';

ALTER TABLE users ADD COLUMN IF NOT EXISTS google_id VARCHAR(255);

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_google_id ON users(google_id) WHERE google_id IS NOT NULL AND is_deleted = FALSE;
