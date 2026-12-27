-- Replace legacy facility_policies with the 7 standard house-rule & cancellation
-- policies for every existing non-deleted hotel and marriage hall.
-- Uses only (facility_id, policy_type, description, created_at, updated_at) so it
-- remains compatible with databases that predate optional columns like status.

DELETE FROM facility_policies
WHERE facility_id IN (
    SELECT id
    FROM facilities
    WHERE is_deleted = FALSE
      AND type IN ('HOTEL', 'MARRIAGE_HALL')
);

WITH hotel_policies (ord, policy_type, description) AS (
    VALUES
        (0, 'Cancellation policy', 'Free cancellation up to 24 hours before check-in (2:00 PM). Cancellations within 24 hours or no-shows incur a 1-night retention charge.'),
        (1, 'Age restriction', 'Primary guest must be at least 18 years old to check in. Guests under 18 must be accompanied by a parent or legal guardian.'),
        (2, 'ID proof', 'All adult guests must present an original government-issued photo ID (Aadhaar Card, Passport, Driving Licence, or Voter ID) at check-in. PAN cards are not accepted.'),
        (3, 'Are local IDs allowed?', 'Yes, guests with valid local city government photo IDs are allowed to check in.'),
        (4, 'Are unmarried couples allowed?', 'Yes, unmarried couples aged 18 and above are welcome with valid government-issued photo IDs for both guests.'),
        (5, 'Is smoking allowed?', 'Smoking is strictly prohibited inside non-smoking rooms and indoor corridors. Designated smoking rooms and outdoor smoking zones are available.'),
        (6, 'Is drinking allowed?', 'Yes, alcohol is permitted inside private guest rooms and licensed in-house bar or dining areas. Outside alcohol is not allowed in public areas.')
),
hall_policies (ord, policy_type, description) AS (
    VALUES
        (0, 'Cancellation policy', 'Full refund if cancelled 30 or more days before the event date; 50% refund between 15 and 29 days; non-refundable within 14 days of the event.'),
        (1, 'Age restriction', 'The primary booking holder must be at least 21 years old. Guests of all ages are welcome for weddings and family functions.'),
        (2, 'ID proof', 'A valid government-issued photo ID (Aadhaar Card, Passport, Driving Licence, or Voter ID) of the primary booking organizer is mandatory at confirmation and event check-in.'),
        (3, 'Are local IDs allowed?', 'Yes, local city government photo IDs with valid address proof are accepted for marriage hall and event bookings.'),
        (4, 'Are unmarried couples allowed?', 'Banquet hall bookings are open to all family, wedding, and social events. Overnight bridal or guest suites (if included) require valid photo IDs for all adult occupants.'),
        (5, 'Is smoking allowed?', 'No, smoking is strictly prohibited inside the main banquet hall, mandap, and dining areas. Smoking is allowed only in designated outdoor zones.'),
        (6, 'Is drinking allowed?', 'Alcohol is permitted only for private receptions or cocktail events with a valid state excise one-day liquor permit and prior venue management approval.')
)
INSERT INTO facility_policies (facility_id, policy_type, description, created_at, updated_at)
SELECT
    f.id,
    p.policy_type,
    p.description,
    CURRENT_TIMESTAMP + (p.ord * INTERVAL '1 second'),
    CURRENT_TIMESTAMP
FROM facilities f
JOIN hotel_policies p ON f.type = 'HOTEL'
WHERE f.is_deleted = FALSE
UNION ALL
SELECT
    f.id,
    p.policy_type,
    p.description,
    CURRENT_TIMESTAMP + (p.ord * INTERVAL '1 second'),
    CURRENT_TIMESTAMP
FROM facilities f
JOIN hall_policies p ON f.type = 'MARRIAGE_HALL'
WHERE f.is_deleted = FALSE;
