-- Align default marketplace advance policy from 50% to 25% so paying the 25%
-- advance immediately confirms the booking.
UPDATE payment_policies
   SET advance_percent = 25,
       updated_at = CURRENT_TIMESTAMP
 WHERE scope = 'MARKETPLACE'
   AND facility_id IS NULL
   AND advance_percent = 50;
