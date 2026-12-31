-- Seed Terms & Conditions document in app_settings so the mobile app loads it
-- dynamically from GET /api/v1/terms-conditions without hardcoded legal copy.
INSERT INTO app_settings (key, value, description, is_public, updated_at) VALUES
    ('legal.terms.title', 'Terms & Conditions', 'Title displayed on the Terms & Conditions screen', TRUE, CURRENT_TIMESTAMP),
    (
        'legal.terms.content',
        '<h1>Terms &amp; Conditions</h1>' ||
        '<p>Welcome to ApnaVenue. By accessing or using our mobile application and booking services, you agree to be bound by these Terms &amp; Conditions.</p>' ||
        '<h2>1. Account &amp; Eligibility</h2>' ||
        '<p>You must provide accurate, current, and complete information when creating an account. You are responsible for keeping your login credentials and OTP verification codes confidential.</p>' ||
        '<h2>2. Venue Bookings &amp; Availability</h2>' ||
        '<p>All hotel and marriage hall bookings are subject to availability and venue confirmation. Pricing, capacity, event slots, and cancellation terms shown at checkout apply to your confirmed booking.</p>' ||
        '<h2>3. Payments &amp; Refunds</h2>' ||
        '<p>Payments are processed securely through authorized payment partners. Refunds, if applicable, are calculated according to the venue cancellation policy displayed prior to payment.</p>' ||
        '<h2>4. User Conduct</h2>' ||
        '<p>You agree not to misuse the platform, submit fraudulent bookings or reviews, or attempt unauthorized access to any account or system.</p>' ||
        '<h2>5. Changes to Terms</h2>' ||
        '<p>We may update these Terms &amp; Conditions periodically. Continued use of the app after updates constitutes acceptance of the revised terms.</p>' ||
        '<h2>6. Contact Us</h2>' ||
        '<p>If you have questions about these terms, please reach out through Help &amp; Support inside the app.</p>',
        'HTML content displayed on the Terms & Conditions screen',
        TRUE,
        CURRENT_TIMESTAMP
    )
ON CONFLICT (key) DO NOTHING;
