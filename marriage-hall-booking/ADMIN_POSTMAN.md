# ApnaVenue — Admin APIs Postman Collection Guide

This repository contains a dedicated, production-grade Postman collection for **all Administrator, Super Administrator, and Moderation APIs** across the ApnaVenue platform.

---

## 📁 Collection Files

- Root: `admin_postman_collection.json`
- Backend Directory: `wed/marriage-hall-booking/admin_postman_collection.json`
- Generator Script: `wed/marriage-hall-booking/scripts/gen_admin_postman.js`

To regenerate the collection at any time:
```bash
# Via Makefile:
make admin-postman

# Or directly with Node.js:
node wed/marriage-hall-booking/scripts/gen_admin_postman.js
```

---

## 🚀 Quick Start & Import

1. Open **Postman**.
2. Click **Import** (top left) and choose `admin_postman_collection.json`.
3. Select the collection **ApnaVenue — Admin APIs Collection**.
4. Open **00. Admin Authentication** &rarr; **Admin Login (Get & Store adminToken)**.
5. Click **Send**.
   - The test script logs in with seeded development credentials (`admin@example.com` / `Admin@123`).
   - The test script automatically stores the returned JWT in the collection variable `{{adminToken}}`.
   - **All subsequent requests in the collection automatically inherit this Bearer token!**

---

## 🔑 Collection Variables

The collection comes pre-configured with the following variables:

| Variable | Default Value | Description |
|---|---|---|
| `baseUrl` | `http://localhost:8080` | Local API server endpoint |
| `adminEmail` | `admin@example.com` | Pre-seeded admin user identifier (migration 026) |
| `adminPassword` | `Admin@123` | Pre-seeded admin password |
| `adminToken` | *(Auto-captured on login)* | Bearer JWT token (`ROLE_ADMIN` / `ROLE_SUPER_ADMIN`) |
| `refreshToken` | *(Auto-captured on login)* | Refresh token |
| `userId` | `1` *(Auto-updated)* | Sample user ID |
| `vendorId` | `1` *(Auto-updated)* | Sample vendor ID |
| `facilityId` | *(Auto-updated from list/create)* | Venue facility UUID |
| `reviewId` | *(Auto-updated from list/seed)* | Review record UUID |
| `couponId` | *(Auto-updated from list/create)* | Platform coupon ID |
| `feedbackId` | *(Auto-updated from list)* | Feedback UUID |
| `faqId` | *(Auto-updated from list/create)* | Help Center FAQ ID |
| `contactUsId` | *(Auto-updated from list)* | Contact Inquiry ID |
| `policyId` | *(Auto-updated from list/draft)* | Privacy policy version ID |
| `paymentId` | *(Auto-updated)* | Payment transaction ID for refunds |
| `bookingId` | *(Auto-updated)* | Customer booking UUID for overrides |
| `fraudReportId` | *(Auto-updated from create)* | Fraud report audit ID |
| `messageId` | *(Auto-updated from list)* | Super Admin Help Center message ID |

---

## 📑 Collection Structure (17 Folders, 59 Endpoints)

### `00. Admin Authentication`
- `POST /api/v1/auth/login` — Logs in with seeded admin credentials and saves `adminToken`.

### `01. Dashboard & Analytics`
- `GET /api/v1/admin/dashboard` — Platform overview metrics (total users, hotels, marriage halls, bookings, gross revenue).
- `GET /api/v1/admin/analytics/decisions` — Admin decision audit trends (approvals, rejections, cancellation analysis).

### `02. User Management`
- `GET /api/v1/admin/users` — Paginated and filtered active user list (`search`, `role`, `status`, `page`, `size`; excludes deleted users).
- `POST /api/v1/admin/users` — Direct provisioning of staff, vendor, or admin accounts (bypasses OTP).
- `PUT /api/v1/admin/users/:id` — Update user details and transition status (`ACTIVE`, `INACTIVE`, `SUSPENDED`).
- `POST /api/v1/admin/block` — Block or unblock users or venue listings (`action`: `BLOCK` | `UNBLOCK`).
- `DELETE /api/v1/admin/users/:id` — Permanently delete user account from the database (returns `409 Conflict` if user has existing bookings/payments).

### `03. Vendor & KYC Management`
- `GET /api/v1/admin/vendors` — List registered vendors with KYC verification status.
- `GET /api/v1/admin/vendors/:vendorId` — Inspect vendor business profile, GST/PAN numbers, and uploaded identity documents.
- `POST /api/v1/admin/vendors/:vendorId/kyc/approve` — Approve vendor KYC application to allow venue listings.
- `POST /api/v1/admin/vendors/:vendorId/kyc/reject` — Reject vendor KYC application with explicit remarks.

### `04. Venue & Facility Approvals`
- `GET /api/v1/admin/facilities` — Moderation facility list across all statuses (`PENDING`, `APPROVED`, `REJECTED`, `BLOCKED`).
- `GET /api/v1/admin/facilities/:id` — Single-call full overview (venue metadata, pricing rules, packages, amenities, media, reviews, owner details).
- `POST /api/v1/admin/facilities/:id/approve?status=APPROVED` — Approve facility listing for public search.
- `POST /api/v1/admin/facilities/:id/approve?status=REJECTED` — Reject or block a venue listing.
- `PATCH /api/v1/admin/facilities/:id` — Granular partial update of facility fields (name, pricing, discounts, phone, status, featured flag).
- `PUT /api/v1/admin/facilities/:id/rating` — Pin manual/imported rating and review count for migrated venues.
- `DELETE /api/v1/admin/facilities/:id/rating` — Unpin manual rating and resume dynamic recomputation from platform reviews.

### `05. Venue Content & Moderation Overrides`
- `POST /api/v1/facilities/:id/amenities/:amenityId` — Attach amenity tag (AC, Parking, Catering) to venue.
- `DELETE /api/v1/facilities/:id/amenities/:amenityId` — Detach amenity tag from venue.
- `POST /api/v1/facilities/:id/block` — Block a venue listing (`BLOCKED`).
- `POST /api/v1/facilities/:id/unblock` — Unblock a `BLOCKED` venue listing back to `APPROVED` (Admin only).

### `06. Ratings & Reviews Moderation`
- `GET /api/v1/admin/reviews` — Moderation queue for submitted customer reviews.
- `POST /api/v1/admin/reviews` — Admin seed review creation (bypasses booking constraint).
- `PUT /api/v1/admin/reviews/:id` — Edit review rating, title, or comments.
- `PATCH /api/v1/admin/reviews/:id/approve` — Approve review to display on live venue page.
- `PATCH /api/v1/admin/reviews/:id/reject` — Reject and hide offensive or fake reviews.
- `DELETE /api/v1/admin/reviews/:id` — Permanently delete a review row.

### `07. Platform Coupons Management`
- `GET /api/v1/admin/coupons` — List platform-wide global promotional coupons.
- `POST /api/v1/admin/coupons` — Create global promotional coupon (percentage/flat, min spend, max discount, validity dates).
- `PUT /api/v1/admin/coupons/:id` — Update discount terms or usage limits.
- `DELETE /api/v1/admin/coupons/:id` — Deactivate or remove a promotional coupon.

### `08. App Feedback`
- `GET /api/admin/feedback` — List user ratings and bug reports submitted through mobile apps.

### `09. Platform FAQs Management`
- `GET /api/v1/admin/faqs` — List platform FAQs.
- `POST /api/v1/admin/faqs` — Create rich HTML FAQ item for Help Center.
- `GET /api/v1/admin/faqs/:faqId` — Get FAQ record details.
- `PUT /api/v1/admin/faqs/:faqId` — Update FAQ question, answer, or display order.
- `DELETE /api/v1/admin/faqs/:faqId` — Delete obsolete FAQ.

### `10. Contact Us Inquiries`
- `GET /api/v1/contact-us` — Customer contact submissions and partner inquiries.
- `GET /api/v1/contact-us/:id` — Inspect inquiry message, user email, and phone.
- `DELETE /api/v1/contact-us/:id` — Soft-delete spam inquiries.

### `11. Privacy Policy Management`
- `GET /api/admin/privacy-policy` — View list of privacy policy drafts and versions.
- `POST /api/admin/privacy-policy` — Draft new version of the privacy policy.
- `PUT /api/admin/privacy-policy/:id` — Edit policy draft.

### `12. Customer Support Helpline Settings`
- `GET /api/v1/admin/support` — View customer support email, phone, WhatsApp number, hours, and address.
- `PUT /api/v1/admin/support` — Live-update official support channels shown in mobile applications.

### `13. Payment & Cancellation Policy Settings`
- `GET /api/v1/payment-policies` — View default marketplace deposit rules and cancellation penalties.
- `PUT /api/v1/payment-policies` — Update default marketplace payment policies.
- `GET /api/v1/facilities/:facilityId/payment-policy` — Read venue-specific payment policy overrides.
- `PUT /api/v1/facilities/:facilityId/payment-policy` — Override payment and cancellation terms for a specific venue.

### `14. Refunds & Booking Overrides`
- `POST /api/v1/refunds/:paymentId` — Issue partial or full refund on a completed booking payment.
- `POST /api/v1/bookings/:id/confirm` — Admin override to confirm a booking directly.
- `POST /api/v1/bookings/:id/reject` — Admin override to reject a disputed booking.
- `POST /api/v1/bookings/:id/status` — Transition booking state.

### `15. Fraud Reports`
- `POST /api/v1/admin/fraud-reports` — Create fraud alert against user, vendor, or facility.

### `16. Super Admin Help Center`
- `GET /api/v1/super-admin/help/messages` — Review customer support inquiries submitted to super admins.
- `GET /api/v1/super-admin/help/messages/:messageId` — Read support message (automatically transitions status from `NEW` to `READ`).
- `DELETE /api/v1/super-admin/help/messages/:messageId` — Delete resolved support ticket.

---

## 🧪 Automated Testing with Newman

You can run automated tests against the admin collection using [Newman](https://www.npmjs.com/package/newman):

```bash
# Install newman globally if not already installed
npm install -g newman

# Run the collection against your running server
newman run admin_postman_collection.json --env-var baseUrl=http://localhost:8080
```
