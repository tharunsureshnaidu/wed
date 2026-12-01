# ApnaVenue — Working Admin & Super Admin APIs

Complete reference of **currently active** Admin, Super Admin, and Admin-accessible endpoints verified directly against the Go router (`marriage-hall-booking`). All removed or unimplemented routes are excluded.

- **Base URL:** `{{baseUrl}}` (default `http://localhost:8080`)
- **Auth Header:** `Authorization: Bearer <adminToken>` (obtained from `POST /api/v1/auth/login`)
- **Postman Collection:** `admin_postman_collection.json`

---

## 00. Admin Authentication
| Method | Endpoint | Auth / Role | Description |
|---|---|---|---|
| `POST` | `/api/v1/auth/login` | Public | Login with `identifier` and `password` to obtain `accessToken` and `refreshToken`. |

---

## 01. Dashboard & Analytics
| Method | Endpoint | Auth / Role | Description |
|---|---|---|---|
| `GET` | `/api/v1/admin/dashboard` | `ROLE_ADMIN` | Platform overview metrics (total active users, hotels, halls, vendors, facilities, bookings, gross revenue, pending KYC, open fraud reports). |
| `GET` | `/api/v1/admin/analytics/decisions` | `ROLE_ADMIN` | Admin decision audit trends (`entity`, `from`, `until`). |

---

## 02. User Management
| Method | Endpoint | Auth / Role | Description |
|---|---|---|---|
| `GET` | `/api/v1/admin/users` | `ROLE_ADMIN` | Paginated active user list (`search`, `page`, `size`; excludes `is_deleted = TRUE`). |
| `POST` | `/api/v1/admin/users` | `ROLE_ADMIN` | Directly provision an already-verified user/staff/vendor/admin account. |
| `PUT` | `/api/v1/admin/users/{id}` | `ROLE_ADMIN` | Update `fullName` and/or `status` (`ACTIVE`, `INACTIVE`, `SUSPENDED`, `PENDING_VERIFICATION`). |
| `POST` | `/api/v1/admin/block` | `ROLE_ADMIN` | Explicitly block or unblock a user or facility (`action`: `"BLOCK"` \| `"UNBLOCK"`, `type`: `"user"` \| `"HOTEL"` \| `"HALL"` \| `"MARRIAGE_HALL"`, `id`, optional `userId`, `reason`). |
| `DELETE` | `/api/v1/admin/users/{id}` | `ROLE_ADMIN` | Permanently delete a user row from the database (`409 Conflict` if user has dependent bookings, payments, or quotes). |

---

## 03. Vendor & KYC Management
| Method | Endpoint | Auth / Role | Description |
|---|---|---|---|
| `GET` | `/api/v1/admin/vendors` | `ROLE_ADMIN` | List registered vendors (`status`, `search`, `page`, `size`). |
| `GET` | `/api/v1/admin/vendors/{vendorId}` | `ROLE_ADMIN` | Inspect vendor business profile, bank details, KYC documents, and facility count. |
| `POST` | `/api/v1/admin/vendors/{vendorId}/kyc/approve` | `ROLE_ADMIN` | Approve vendor KYC application. |
| `POST` | `/api/v1/admin/vendors/{vendorId}/kyc/reject` | `ROLE_ADMIN` | Reject vendor KYC application (`reason` via query or JSON body). |

---

## 04. Venue & Facility Approvals
| Method | Endpoint | Auth / Role | Description |
|---|---|---|---|
| `GET` | `/api/v1/admin/facilities` | `ROLE_ADMIN` | List facilities across all statuses (`type`, `status`, `search`, `page`, `size`). |
| `GET` | `/api/v1/admin/facilities/{id}` | `ROLE_ADMIN` | Single-call full venue overview (metadata, packages, amenities, images, reviews, owner info). |
| `POST` | `/api/v1/admin/facilities/{id}/approve` | `ROLE_ADMIN` | Set facility moderation status via `?status=APPROVED\|REJECTED\|BLOCKED\|PENDING` (defaults to `APPROVED`). |
| `PATCH` | `/api/v1/admin/facilities/{id}` | `ROLE_ADMIN` | Partial update of facility fields (name, pricing, discounts, contact info, coordinates, status, featured flag). |
| `PUT` | `/api/v1/admin/facilities/{id}/rating` | `ROLE_ADMIN` | Pin manual `avgRating` and `reviewCount` on a facility. |
| `DELETE` | `/api/v1/admin/facilities/{id}/rating` | `ROLE_ADMIN` | Unpin manual rating and resume automatic calculation from reviews. |

---

## 05. Venue Content & Moderation Overrides
| Method | Endpoint | Auth / Role | Description |
|---|---|---|---|
| `POST` | `/api/v1/facilities/{id}/amenities/{amenityId}` | `ROLE_HALL_OWNER` / `ROLE_ADMIN` | Attach an amenity tag to a facility. |
| `DELETE` | `/api/v1/facilities/{id}/amenities/{amenityId}` | `ROLE_HALL_OWNER` / `ROLE_ADMIN` | Detach an amenity tag from a facility. |
| `POST` | `/api/v1/facilities/{id}/block` | `ROLE_HALL_OWNER` / `ROLE_ADMIN` | Set facility status to `BLOCKED` (`409` if already `BLOCKED`). |
| `POST` | `/api/v1/facilities/{id}/unblock` | `ROLE_ADMIN` | Set facility status from `BLOCKED` back to `APPROVED` (Admin only). |

---

## 06. Ratings & Reviews Moderation
| Method | Endpoint | Auth / Role | Description |
|---|---|---|---|
| `GET` | `/api/v1/admin/reviews` | `ROLE_ADMIN` | Moderation queue of reviews (`status`, `facilityId`, `page`, `size`). |
| `POST` | `/api/v1/admin/reviews` | `ROLE_ADMIN` | Seed/create a review directly without a booking ID. |
| `PUT` | `/api/v1/admin/reviews/{id}` | `ROLE_ADMIN` | Update review rating, title, or comment. |
| `PATCH` | `/api/v1/admin/reviews/{id}/approve` | `ROLE_ADMIN` | Approve a review for public display. |
| `PATCH` | `/api/v1/admin/reviews/{id}/reject` | `ROLE_ADMIN` | Reject/hide a review. |
| `DELETE` | `/api/v1/admin/reviews/{id}` | `ROLE_ADMIN` | Permanently delete a review. |

---

## 07. Platform Coupons Management
| Method | Endpoint | Auth / Role | Description |
|---|---|---|---|
| `GET` | `/api/v1/admin/coupons` | `ROLE_ADMIN` | List platform-wide coupons. |
| `POST` | `/api/v1/admin/coupons` | `ROLE_ADMIN` | Create a platform-wide coupon. |
| `PUT` | `/api/v1/admin/coupons/{id}` | `ROLE_ADMIN` | Update a platform-wide coupon. |
| `DELETE` | `/api/v1/admin/coupons/{id}` | `ROLE_ADMIN` | Delete/deactivate a platform-wide coupon. |

---

## 08. App Feedback
| Method | Endpoint | Auth / Role | Description |
|---|---|---|---|
| `GET` | `/api/admin/feedback` | `ROLE_ADMIN` | List app feedback submissions (`page`, `size`, `status`, `rating`, `search`, `sort`). |

---

## 09. Platform FAQs Management
| Method | Endpoint | Auth / Role | Description |
|---|---|---|---|
| `GET` | `/api/v1/admin/faqs` | `ROLE_ADMIN` | List platform FAQs (`page`, `size`). *(Also mounted at `/api/admin/faqs`)* |
| `POST` | `/api/v1/admin/faqs` | `ROLE_ADMIN` | Create a new FAQ item. *(Also mounted at `/api/admin/faqs`)* |
| `GET` | `/api/v1/admin/faqs/{faqId}` | `ROLE_ADMIN` | Get FAQ details by ID. *(Also mounted at `/api/admin/faqs/{faqId}`)* |
| `PUT` | `/api/v1/admin/faqs/{faqId}` | `ROLE_ADMIN` | Update FAQ question, answer, display order, or active status. *(Also mounted at `/api/admin/faqs/{faqId}`)* |
| `DELETE` | `/api/v1/admin/faqs/{faqId}` | `ROLE_ADMIN` | Delete an FAQ item. *(Also mounted at `/api/admin/faqs/{faqId}`)* |

---

## 10. Contact Us Inquiries
| Method | Endpoint | Auth / Role | Description |
|---|---|---|---|
| `GET` | `/api/v1/contact-us` | `ROLE_ADMIN` | List contact inquiries (`page`, `size`, `status`). *(Also mounted at `/api/contact-us`)* |
| `GET` | `/api/v1/contact-us/{id}` | `ROLE_ADMIN` | Get contact inquiry details by ID. *(Also mounted at `/api/contact-us/{id}`)* |
| `DELETE` | `/api/v1/contact-us/{id}` | `ROLE_ADMIN` | Soft-delete a contact inquiry. *(Also mounted at `/api/contact-us/{id}`)* |

---

## 11. Privacy Policy Management
| Method | Endpoint | Auth / Role | Description |
|---|---|---|---|
| `GET` | `/api/admin/privacy-policy` | `ROLE_ADMIN` | List all privacy policy versions and drafts. |
| `POST` | `/api/admin/privacy-policy` | `ROLE_ADMIN` | Create a new privacy policy draft version. |
| `PUT` | `/api/admin/privacy-policy/{id}` | `ROLE_ADMIN` | Update privacy policy draft content/title/version. |

---

## 12. Support Helpline Settings
| Method | Endpoint | Auth / Role | Description |
|---|---|---|---|
| `GET` | `/api/v1/admin/support` | `ROLE_ADMIN` | Get customer support contact settings. |
| `PUT` | `/api/v1/admin/support` | `ROLE_ADMIN` | Update support email, phone, WhatsApp, hours, and address. |

---

## 13. Payment & Cancellation Policy Settings
| Method | Endpoint | Auth / Role | Description |
|---|---|---|---|
| `GET` | `/api/v1/payment-policies` | Authenticated | Get default marketplace payment & cancellation policy. |
| `PUT` | `/api/v1/payment-policies` | `ROLE_ADMIN` | Update default marketplace payment & cancellation policy. |
| `GET` | `/api/v1/facilities/{facilityId}/payment-policy` | Authenticated | Get venue-specific payment policy override. |
| `PUT` | `/api/v1/facilities/{facilityId}/payment-policy` | `ROLE_ADMIN` / `ROLE_HALL_OWNER` | Set venue-specific payment policy override. |

---

## 14. Refunds & Booking Overrides
| Method | Endpoint | Auth / Role | Description |
|---|---|---|---|
| `POST` | `/api/v1/refunds/{paymentId}` | `ROLE_ADMIN` / `ROLE_HALL_OWNER` | Initiate partial or full refund for a payment. |
| `POST` | `/api/v1/bookings/{id}/confirm` | `ROLE_HALL_OWNER` / `ROLE_ADMIN` | Confirm a booking. |
| `POST` | `/api/v1/bookings/{id}/reject` | `ROLE_HALL_OWNER` / `ROLE_ADMIN` | Reject a booking. |
| `POST` | `/api/v1/bookings/{id}/status` | `ROLE_HALL_OWNER` / `ROLE_ADMIN` | Transition booking status (`confirm` or `reject`; also supports `PUT`/`PATCH`). |

---

## 15. Fraud Reports
| Method | Endpoint | Auth / Role | Description |
|---|---|---|---|
| `POST` | `/api/v1/admin/fraud-reports` | `ROLE_ADMIN` | Create a fraud report (`targetType`, `targetId`, `reason` query params). |

---

## 16. Super Admin Help Center
| Method | Endpoint | Auth / Role | Description |
|---|---|---|---|
| `GET` | `/api/v1/super-admin/help/messages` | `ROLE_SUPER_ADMIN` | List Help Center support messages (`limit`, `page`, `status`, `sort`, `order`). |
| `GET` | `/api/v1/super-admin/help/messages/{messageId}` | `ROLE_SUPER_ADMIN` | Read a support message (auto-marks `NEW` messages as `READ`). |
| `DELETE` | `/api/v1/super-admin/help/messages/{messageId}` | `ROLE_SUPER_ADMIN` | Soft-delete a support message. |
