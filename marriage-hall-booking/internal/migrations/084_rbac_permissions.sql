-- Role-Based Access Control (RBAC): permission keys and role->permission mappings
-- for Admin (ROLE_SUPER_ADMIN, ROLE_ADMIN, ROLE_STAFF) and Vendor (ROLE_HALL_OWNER).

CREATE TABLE IF NOT EXISTS permissions (
    id SERIAL PRIMARY KEY,
    perm_key VARCHAR(100) UNIQUE NOT NULL,
    module VARCHAR(50) NOT NULL,
    description TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS role_permissions (
    role_id INT NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    permission_id INT NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (role_id, permission_id)
);

CREATE INDEX IF NOT EXISTS idx_role_permissions_role_id
    ON role_permissions (role_id);

-- Ensure all expected roles exist (safe on partial/fresh DBs).
INSERT INTO roles (role_name) VALUES
    ('ROLE_CUSTOMER'),
    ('ROLE_HALL_OWNER'),
    ('ROLE_ADMIN'),
    ('ROLE_STAFF'),
    ('ROLE_SUPER_ADMIN')
ON CONFLICT (role_name) DO NOTHING;

-- Seed canonical permission keys.
INSERT INTO permissions (perm_key, module, description) VALUES
    -- Shared portal pages
    ('home', 'common', 'Access portal home overview'),
    ('about_us', 'common', 'View or manage About Us information'),
    ('settings', 'common', 'Access portal settings'),

    -- Admin / Staff permissions
    ('dashboard', 'admin', 'View admin dashboard metrics'),
    ('analytics', 'admin', 'View admin decision analytics'),
    ('users', 'users', 'View user accounts'),
    ('users_create', 'users', 'Create new user accounts'),
    ('users_update', 'users', 'Update user accounts'),
    ('users_delete', 'users', 'Delete user accounts'),
    ('users_block', 'users', 'Block or unblock user accounts'),
    ('vendors', 'vendors', 'View vendor accounts and details'),
    ('vendors_kyc_approve', 'vendors', 'Approve vendor KYC submissions'),
    ('vendors_kyc_reject', 'vendors', 'Reject vendor KYC submissions'),
    ('facilities', 'facilities', 'View all facilities and venues'),
    ('facilities_approve', 'facilities', 'Approve or block facilities'),
    ('facilities_manage', 'facilities', 'Edit facilities and admin ratings'),
    ('bookings', 'bookings', 'View platform bookings'),
    ('bookings_decide', 'bookings', 'Approve or reject bookings'),
    ('coupons', 'coupons', 'Manage platform coupons'),
    ('reviews', 'reviews', 'Moderate and manage reviews'),
    ('feedback', 'feedback', 'View and update user feedback'),
    ('help_messages', 'support', 'Manage super-admin help center messages'),
    ('contact_us', 'support', 'Manage contact-us inquiries'),
    ('support', 'support', 'Manage support details and terms'),
    ('faqs', 'cms', 'Manage platform FAQs'),
    ('privacy_policy', 'cms', 'Manage privacy policy versions'),
    ('fraud_reports', 'moderation', 'Create and manage fraud reports'),
    ('rbac_manage', 'rbac', 'View and update role permission mappings'),

    -- Vendor (ROLE_HALL_OWNER) permissions
    ('vendor_dashboard', 'vendor', 'View vendor dashboard metrics'),
    ('vendor_profile', 'vendor', 'View and update vendor business profile'),
    ('vendor_kyc', 'vendor', 'Submit and update vendor KYC details'),
    ('vendor_bank', 'vendor', 'Manage vendor bank payout details'),
    ('my_facilities', 'vendor_facilities', 'View own facilities and venues'),
    ('facility_manage', 'vendor_facilities', 'Create, update, and delete own facilities'),
    ('facility_inventory', 'vendor_facilities', 'Manage rooms, halls, and pricing policies'),
    ('facility_media', 'vendor_facilities', 'Manage facility media and cover images'),
    ('vendor_bookings', 'vendor_bookings', 'View bookings for own facilities'),
    ('vendor_bookings_decide', 'vendor_bookings', 'Confirm or reject facility bookings'),
    ('vendor_quotes', 'vendor_quotes', 'View and reply to customer quote requests'),
    ('vendor_coupons', 'vendor_coupons', 'Create and manage facility coupons'),
    ('vendor_payment_policy', 'vendor_payments', 'Configure facility payment policies')
ON CONFLICT (perm_key) DO NOTHING;

-- ROLE_SUPER_ADMIN receives all admin & super-admin permissions.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
  FROM roles r
  JOIN permissions p ON p.perm_key IN (
      'home', 'about_us', 'settings',
      'dashboard', 'analytics',
      'users', 'users_create', 'users_update', 'users_delete', 'users_block',
      'vendors', 'vendors_kyc_approve', 'vendors_kyc_reject',
      'facilities', 'facilities_approve', 'facilities_manage',
      'bookings', 'bookings_decide',
      'coupons', 'reviews', 'feedback',
      'help_messages', 'contact_us', 'support',
      'faqs', 'privacy_policy', 'fraud_reports',
      'rbac_manage'
  )
 WHERE r.role_name = 'ROLE_SUPER_ADMIN'
ON CONFLICT DO NOTHING;

-- ROLE_ADMIN receives standard admin permissions (excludes super-admin only keys).
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
  FROM roles r
  JOIN permissions p ON p.perm_key IN (
      'home', 'about_us', 'settings',
      'dashboard', 'analytics',
      'users', 'users_create', 'users_update', 'users_block',
      'vendors', 'vendors_kyc_approve', 'vendors_kyc_reject',
      'facilities', 'facilities_approve', 'facilities_manage',
      'bookings', 'bookings_decide',
      'coupons', 'reviews', 'feedback',
      'contact_us', 'support',
      'faqs', 'privacy_policy', 'fraud_reports'
  )
 WHERE r.role_name = 'ROLE_ADMIN'
ON CONFLICT DO NOTHING;

-- ROLE_STAFF receives operational read & support permissions.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
  FROM roles r
  JOIN permissions p ON p.perm_key IN (
      'home', 'about_us',
      'dashboard',
      'vendors', 'facilities', 'bookings',
      'reviews', 'feedback', 'contact_us', 'support', 'faqs'
  )
 WHERE r.role_name = 'ROLE_STAFF'
ON CONFLICT DO NOTHING;

-- ROLE_HALL_OWNER receives vendor permissions.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
  FROM roles r
  JOIN permissions p ON p.perm_key IN (
      'home', 'about_us', 'settings',
      'vendor_dashboard', 'vendor_profile', 'vendor_kyc', 'vendor_bank',
      'my_facilities', 'facility_manage', 'facility_inventory', 'facility_media',
      'vendor_bookings', 'vendor_bookings_decide',
      'vendor_quotes', 'vendor_coupons', 'vendor_payment_policy'
  )
 WHERE r.role_name = 'ROLE_HALL_OWNER'
ON CONFLICT DO NOTHING;
