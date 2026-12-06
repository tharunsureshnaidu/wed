-- Remove third-party placeholder contact strings seeded in migrations 043 & 052
-- without touching values already customized by an administrator.

UPDATE app_settings
   SET value = '',
       updated_at = CURRENT_TIMESTAMP
 WHERE key = 'support.email'
   AND value = 'support@tripfactory.travel';

UPDATE app_settings
   SET value = '',
       updated_at = CURRENT_TIMESTAMP
 WHERE key = 'support.phone'
   AND value = '+91 80 4000 0000';

UPDATE privacy_policies
   SET content = REPLACE(
           content,
           'please contact us at support@tripfactory.travel.',
           'please contact our support team through the Help Center in the app.'
       ),
       updated_at = CURRENT_TIMESTAMP
 WHERE content LIKE '%support@tripfactory.travel%';
