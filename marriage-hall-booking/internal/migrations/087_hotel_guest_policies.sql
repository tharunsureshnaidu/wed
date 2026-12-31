-- Hotel-specific guest policy flags (tri-state: TRUE = allowed, FALSE = not allowed, NULL = not specified).
-- Strictly applicable to facilities with type = 'HOTEL'.
ALTER TABLE facilities
    ADD COLUMN IF NOT EXISTS couple_friendly BOOLEAN,
    ADD COLUMN IF NOT EXISTS local_id_accepted BOOLEAN;

CREATE INDEX IF NOT EXISTS idx_facilities_hotel_policies
    ON facilities (couple_friendly, local_id_accepted)
    WHERE type = 'HOTEL' AND is_deleted = FALSE;
