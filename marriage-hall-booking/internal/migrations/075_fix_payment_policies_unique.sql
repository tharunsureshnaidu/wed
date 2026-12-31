-- Fix PostgreSQL NULL uniqueness gap on payment_policies(scope, facility_id).
-- In PostgreSQL, NULL != NULL under standard UNIQUE constraints, allowing multiple
-- MARKETPLACE rows (facility_id IS NULL) instead of updating on conflict.

-- 1. Keep only the latest MARKETPLACE policy row if duplicates accumulated.
DELETE FROM payment_policies
 WHERE scope = 'MARKETPLACE'
   AND facility_id IS NULL
   AND id NOT IN (
       SELECT id
         FROM payment_policies
        WHERE scope = 'MARKETPLACE' AND facility_id IS NULL
        ORDER BY updated_at DESC, id DESC
        LIMIT 1
   );

-- 2. Keep only the latest VENUE policy row per facility if duplicates exist.
DELETE FROM payment_policies a
 USING payment_policies b
 WHERE a.scope = 'VENUE'
   AND b.scope = 'VENUE'
   AND a.facility_id = b.facility_id
   AND (
       a.updated_at < b.updated_at
       OR (a.updated_at = b.updated_at AND a.id < b.id)
   );

-- 3. Enforce invariant between scope and facility_id.
ALTER TABLE payment_policies DROP CONSTRAINT IF EXISTS chk_payment_policies_scope_facility;
ALTER TABLE payment_policies ADD CONSTRAINT chk_payment_policies_scope_facility
    CHECK (
        (scope = 'MARKETPLACE' AND facility_id IS NULL) OR
        (scope = 'VENUE' AND facility_id IS NOT NULL)
    );

-- 4. Replace NULL-vulnerable UNIQUE constraint with partial unique indexes.
ALTER TABLE payment_policies DROP CONSTRAINT IF EXISTS payment_policy_scope_facility_unique;

CREATE UNIQUE INDEX IF NOT EXISTS uq_payment_policies_marketplace
    ON payment_policies (scope)
    WHERE scope = 'MARKETPLACE' AND facility_id IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_payment_policies_venue
    ON payment_policies (scope, facility_id)
    WHERE scope = 'VENUE' AND facility_id IS NOT NULL;
