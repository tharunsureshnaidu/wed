-- 078_booking_coupon_code_widen.sql
-- Two stacked coupons joined with ", " can exceed VARCHAR(50).
ALTER TABLE bookings ALTER COLUMN coupon_code TYPE VARCHAR(120);
