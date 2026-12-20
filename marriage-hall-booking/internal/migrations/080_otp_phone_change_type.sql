-- Allow PHONE_CHANGE OTPs so authenticated mobile-number changes stay strictly
-- isolated from signup PHONE_VERIFICATION OTPs and cannot be requested via
-- public /api/v1/auth/otp/resend.
ALTER TABLE otp_verification
    DROP CONSTRAINT IF EXISTS otp_verification_otp_type_check;

ALTER TABLE otp_verification
    ADD CONSTRAINT otp_verification_otp_type_check
    CHECK (otp_type IN (
        'EMAIL_VERIFICATION',
        'PHONE_VERIFICATION',
        'PASSWORD_RESET',
        'LOGIN_2FA',
        'PHONE_CHANGE'
    ));
