-- Track when a user accepted the Terms & Conditions and Privacy Policy
-- (nullable so existing legacy accounts remain valid until next accepted login).
ALTER TABLE users ADD COLUMN IF NOT EXISTS terms_accepted_at TIMESTAMPTZ;
ALTER TABLE users ADD COLUMN IF NOT EXISTS terms_version TEXT;
