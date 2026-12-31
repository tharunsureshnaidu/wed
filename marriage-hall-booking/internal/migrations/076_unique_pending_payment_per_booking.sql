-- Enforce at most one open PENDING payment per booking at the database level
-- so non-locking CreateOrder calls across concurrent requests/replicas cannot
-- create duplicate pending orders for the same booking.

WITH ranked_pending AS (
    SELECT id,
           ROW_NUMBER() OVER (PARTITION BY booking_id ORDER BY created_at DESC, id DESC) AS rn
      FROM payments
     WHERE status = 'PENDING'
)
UPDATE payments
   SET status = 'FAILED',
       failure_reason = COALESCE(NULLIF(failure_reason, ''), 'Superseded by newer payment order'),
       updated_at = CURRENT_TIMESTAMP
 WHERE id IN (SELECT id FROM ranked_pending WHERE rn > 1);

CREATE UNIQUE INDEX IF NOT EXISTS uq_payments_one_pending_per_booking
    ON payments (booking_id)
    WHERE status = 'PENDING';
