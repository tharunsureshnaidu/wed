# ApnaVenue — Admin & Super Admin APIs (With Responses)

Complete reference of **currently active** Admin, Super Admin, and Admin-accessible endpoints verified against the Go backend (`marriage-hall-booking`). All removed or unimplemented routes are excluded.

- **Base URL:** `{{baseUrl}}` (default `http://localhost:8080`)
- **Auth Header:** `Authorization: Bearer <adminToken>`
- **Postman Collection:** `admin_postman_collection.json`

### Standard Response Envelope
Every endpoint returns:
```json
{
  "success": true,
  "message": "...",
  "data": {},
  "timestamp": "2026-12-02T05:15:00Z"
}
```
Error responses return `"success": false`, `"message"`, `"errorCode"`, and `"timestamp"`.

---

## 00. Admin Authentication

### `POST /api/v1/auth/login`
- **Auth:** Public
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Login successful",
  "data": {
    "accessToken": "<jwt>",
    "refreshToken": "<token>",
    "user": {
      "id": 1,
      "fullName": "Platform Admin",
      "email": "admin@example.com",
      "phoneNumber": null,
      "roles": ["ROLE_ADMIN"]
    }
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

---

## 01. Dashboard & Analytics

### `GET /api/v1/admin/dashboard`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Dashboard retrieved successfully",
  "data": {
    "totalUsers": 120,
    "totalHotels": 25,
    "totalMarriageHalls": 40,
    "totalVendors": 30,
    "totalFacilities": 65,
    "totalBookings": 210,
    "confirmedBookings": 150,
    "grossRevenue": 1250000,
    "totalRevenue": 1250000,
    "pendingKyc": 4,
    "openFraudReports": 1
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `GET /api/v1/admin/analytics/decisions`
- **Auth:** `ROLE_ADMIN`
- **Query:** `entity` (`booking` | `facility`), `from` (`YYYY-MM-DD`), `until` (`YYYY-MM-DD`)
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Decision analytics retrieved successfully",
  "data": {
    "entity": "booking",
    "counts": {
      "CONFIRMED": 42,
      "REJECTED": 5
    }
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

---

## 02. User Management

### `GET /api/v1/admin/users`
- **Auth:** `ROLE_ADMIN`
- **Query:** `page`, `size`, `search` *(excludes `is_deleted = TRUE`)*
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Users retrieved successfully",
  "data": {
    "content": [
      {
        "id": 1,
        "fullName": "Platform Admin",
        "email": "admin@example.com",
        "phoneNumber": null,
        "status": "ACTIVE",
        "isDeleted": false,
        "createdAt": "2026-10-01T10:00:00Z",
        "roles": ["ROLE_ADMIN"]
      }
    ],
    "page": 0,
    "size": 20,
    "totalElements": 1,
    "totalPages": 1
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `POST /api/v1/admin/users`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "User created successfully",
  "data": {
    "id": 15,
    "fullName": "Rahul Staff Admin",
    "email": "staff+test@apnavenue.com",
    "phoneNumber": "+919876500001",
    "status": "ACTIVE",
    "roles": ["ROLE_STAFF"]
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `PUT /api/v1/admin/users/{id}`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "User updated successfully",
  "data": null,
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `POST /api/v1/admin/block`
- **Auth:** `ROLE_ADMIN`
- **Body:** `{"id": "...", "type": "user|HOTEL|HALL|MARRIAGE_HALL", "action": "BLOCK|UNBLOCK", "reason": "..."}`
- **Response (`200 OK`):**
  - User block: `"User blocked successfully"` (or `"User unblocked successfully"`)
  - Facility block: `"Facility blocked successfully"` (or `"Facility unblocked successfully"`)
```json
{
  "success": true,
  "message": "User blocked successfully",
  "data": null,
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `DELETE /api/v1/admin/users/{id}`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):** *(returns `409 USER_HAS_DEPENDENCIES` if user has bookings/payments/quotes)*
```json
{
  "success": true,
  "message": "User deleted successfully",
  "data": null,
  "timestamp": "2026-12-02T05:15:00Z"
}
```

---

## 03. Vendor & KYC Management

### `GET /api/v1/admin/vendors`
- **Auth:** `ROLE_ADMIN`
- **Query:** `status`, `search`, `page`, `size`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Vendors retrieved successfully",
  "data": {
    "content": [
      {
        "id": "uuid",
        "userId": 5,
        "businessName": "Royal Heritage Banquets",
        "kycStatus": "PENDING",
        "ownerName": "Rajesh Verma",
        "ownerEmail": "vendor@example.com",
        "ownerPhone": "+919876543210"
      }
    ],
    "page": 0,
    "size": 20,
    "totalElements": 1,
    "totalPages": 1
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `GET /api/v1/admin/vendors/{vendorId}`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Vendor retrieved successfully",
  "data": {
    "id": "uuid",
    "userId": 5,
    "businessName": "Royal Heritage Banquets",
    "businessAddress": "MG Road, Bengaluru",
    "businessDescription": "...",
    "businessType": "MARRIAGE_HALL",
    "kycStatus": "PENDING",
    "kycDocumentUrl": "https://...",
    "kycRejectionReason": null,
    "bankAccountMasked": "XXXX1234",
    "bankIfsc": "HDFC0001234",
    "ownerName": "Rajesh Verma",
    "ownerEmail": "vendor@example.com",
    "ownerPhone": "+919876543210",
    "facilityCount": 2
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `POST /api/v1/admin/vendors/{vendorId}/kyc/approve`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Vendor KYC approved",
  "data": null,
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `POST /api/v1/admin/vendors/{vendorId}/kyc/reject`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Vendor KYC rejected",
  "data": null,
  "timestamp": "2026-12-02T05:15:00Z"
}
```

---

## 04. Venue & Facility Approvals

### `GET /api/v1/admin/facilities`
- **Auth:** `ROLE_ADMIN`
- **Query:** `type`, `status`, `search`, `page`, `size`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Facilities retrieved successfully",
  "data": {
    "content": [
      {
        "id": "uuid",
        "name": "Grand Royal Palace",
        "type": "HALL",
        "status": "PENDING",
        "ownerId": 5,
        "city": "Bengaluru",
        "coverImage": "https://..."
      }
    ],
    "page": 0,
    "size": 20,
    "totalElements": 1,
    "totalPages": 1
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `GET /api/v1/admin/facilities/{id}`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Facility retrieved successfully",
  "data": {
    "id": "uuid",
    "name": "Grand Royal Palace",
    "type": "HALL",
    "status": "PENDING",
    "city": "Bengaluru",
    "basePricePerDay": 125000,
    "avgRating": 4.5,
    "reviewCount": 180,
    "ratingManual": true,
    "isVerified": true,
    "isFeatured": true,
    "coverImage": "https://...",
    "amenities": [],
    "images": [],
    "roomTypes": [],
    "hourlyPackages": [],
    "addons": [],
    "policies": [],
    "faqs": [],
    "reviews": []
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `POST /api/v1/admin/facilities/{id}/approve`
- **Auth:** `ROLE_ADMIN`
- **Query:** `status=APPROVED|REJECTED|BLOCKED|PENDING` (default `APPROVED`)
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Facility APPROVED",
  "data": null,
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `PATCH /api/v1/admin/facilities/{id}`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Facility updated",
  "data": {
    "id": "uuid",
    "name": "Grand Royal Palace & Convention Center",
    "status": "APPROVED"
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `PUT /api/v1/admin/facilities/{id}/rating`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Rating pinned",
  "data": {
    "avgRating": 4.5,
    "reviewCount": 180,
    "ratingManual": true
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `DELETE /api/v1/admin/facilities/{id}/rating`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Rating unpinned",
  "data": {
    "avgRating": 4.2,
    "reviewCount": 12,
    "ratingManual": false
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

---

## 05. Venue Content & Moderation Overrides

### `POST /api/v1/facilities/{id}/amenities/{amenityId}`
- **Auth:** `ROLE_HALL_OWNER` / `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Amenity added",
  "data": null,
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `DELETE /api/v1/facilities/{id}/amenities/{amenityId}`
- **Auth:** `ROLE_HALL_OWNER` / `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Amenity removed",
  "data": null,
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `POST /api/v1/facilities/{id}/block`
- **Auth:** `ROLE_HALL_OWNER` / `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Facility BLOCKED",
  "data": {
    "id": "uuid",
    "status": "BLOCKED"
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `POST /api/v1/facilities/{id}/unblock`
- **Auth:** `ROLE_ADMIN` only
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Facility APPROVED",
  "data": {
    "id": "uuid",
    "status": "APPROVED"
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

---

## 06. Ratings & Reviews Moderation

### `GET /api/v1/admin/reviews`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Reviews retrieved",
  "data": {
    "content": [
      {
        "id": "uuid",
        "facilityId": "uuid",
        "userId": 10,
        "rating": 5,
        "title": "Great Venue",
        "comment": "...",
        "status": "PENDING",
        "createdAt": "2026-12-01T10:00:00Z"
      }
    ],
    "page": 0,
    "size": 20,
    "totalElements": 1,
    "totalPages": 1
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `POST /api/v1/admin/reviews`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Review created",
  "data": {
    "id": "uuid",
    "facilityId": "uuid",
    "rating": 5,
    "title": "Spectacular Ambience",
    "comment": "...",
    "status": "APPROVED"
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `PUT /api/v1/admin/reviews/{id}`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Review updated",
  "data": {
    "id": "uuid",
    "rating": 4,
    "title": "Very Good Venue",
    "comment": "..."
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `PATCH /api/v1/admin/reviews/{id}/approve`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Review approved",
  "data": null,
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `PATCH /api/v1/admin/reviews/{id}/reject`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Review rejected",
  "data": null,
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `DELETE /api/v1/admin/reviews/{id}`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Review deleted",
  "data": null,
  "timestamp": "2026-12-02T05:15:00Z"
}
```

---

## 07. Platform Coupons Management

### `GET /api/v1/admin/coupons`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Coupons retrieved successfully",
  "data": [
    {
      "id": "uuid",
      "code": "DIWALI2026",
      "discountType": "PERCENTAGE",
      "discountValue": 15,
      "maxDiscount": 5000,
      "minBookingAmount": 25000,
      "isActive": true
    }
  ],
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `POST /api/v1/admin/coupons`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Coupon created successfully",
  "data": {
    "id": "uuid",
    "code": "DIWALI2026",
    "discountType": "PERCENTAGE",
    "discountValue": 15
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `PUT /api/v1/admin/coupons/{id}`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Coupon updated successfully",
  "data": {
    "id": "uuid",
    "code": "DIWALI2026",
    "discountValue": 20
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `DELETE /api/v1/admin/coupons/{id}`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Coupon deleted successfully",
  "data": null,
  "timestamp": "2026-12-02T05:15:00Z"
}
```

---

## 08. App Feedback

### `GET /api/admin/feedback`
- **Auth:** `ROLE_ADMIN`
- **Query:** `page`, `size`, `status`, `rating`, `search`, `sort`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Feedback retrieved successfully",
  "data": {
    "content": [
      {
        "id": "uuid",
        "userId": 10,
        "rating": 5,
        "message": "Smooth booking experience!",
        "status": "NEW",
        "createdAt": "2026-12-01T10:00:00Z"
      }
    ],
    "page": 0,
    "size": 20,
    "totalElements": 1,
    "totalPages": 1
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

---

## 09. Platform FAQs Management

*(All 5 endpoints are also mounted without `/v1` at `/api/admin/faqs`)*

### `GET /api/v1/admin/faqs`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "FAQs retrieved successfully",
  "data": {
    "content": [
      {
        "id": 1,
        "question": "How do advance payments work?",
        "answer": "<p>...</p>",
        "displayOrder": 1,
        "isActive": true
      }
    ],
    "page": 0,
    "size": 20,
    "totalElements": 1,
    "totalPages": 1
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `POST /api/v1/admin/faqs`
- **Auth:** `ROLE_ADMIN`
- **Response (`201 Created`):**
```json
{
  "success": true,
  "message": "FAQ created successfully",
  "data": {
    "id": 2,
    "question": "How do advance payments work?",
    "answer": "<p>...</p>",
    "displayOrder": 1,
    "isActive": true
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `GET /api/v1/admin/faqs/{faqId}`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "FAQ retrieved successfully",
  "data": {
    "id": 2,
    "question": "How do advance payments work?",
    "answer": "<p>...</p>",
    "displayOrder": 1,
    "isActive": true
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `PUT /api/v1/admin/faqs/{faqId}`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "FAQ updated successfully",
  "data": {
    "id": 2,
    "question": "Updated question",
    "answer": "<p>Updated answer</p>",
    "displayOrder": 1,
    "isActive": true
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `DELETE /api/v1/admin/faqs/{faqId}`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "FAQ deleted successfully",
  "data": null,
  "timestamp": "2026-12-02T05:15:00Z"
}
```

---

## 10. Contact Us Inquiries

*(Also mounted at `/api/contact-us`)*

### `GET /api/v1/contact-us`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Contact inquiries retrieved successfully",
  "data": {
    "content": [
      {
        "id": "uuid",
        "name": "Amit Kumar",
        "email": "amit@example.com",
        "phone": "+919876543210",
        "subject": "Venue Partnership",
        "message": "...",
        "status": "OPEN",
        "createdAt": "2026-12-01T10:00:00Z"
      }
    ],
    "page": 0,
    "size": 20,
    "totalElements": 1,
    "totalPages": 1
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `GET /api/v1/contact-us/{id}`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Contact inquiry retrieved successfully",
  "data": {
    "id": "uuid",
    "name": "Amit Kumar",
    "email": "amit@example.com",
    "phone": "+919876543210",
    "subject": "Venue Partnership",
    "message": "...",
    "status": "OPEN",
    "createdAt": "2026-12-01T10:00:00Z"
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `DELETE /api/v1/contact-us/{id}`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Contact inquiry deleted successfully",
  "data": null,
  "timestamp": "2026-12-02T05:15:00Z"
}
```

---

## 11. Privacy Policy Management

### `GET /api/admin/privacy-policy`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Privacy policies retrieved successfully",
  "data": [
    {
      "id": 1,
      "title": "Platform Privacy Policy v2.1",
      "content": "<h1>Privacy Policy</h1>...",
      "version": "2.1",
      "status": "ACTIVE",
      "createdAt": "2026-12-01T10:00:00Z"
    }
  ],
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `POST /api/admin/privacy-policy`
- **Auth:** `ROLE_ADMIN`
- **Response (`201 Created`):**
```json
{
  "success": true,
  "message": "Privacy Policy created successfully",
  "data": {
    "id": 2,
    "title": "Platform Privacy Policy v2.1",
    "content": "<h1>Privacy Policy</h1>...",
    "version": "2.1",
    "status": "DRAFT"
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `PUT /api/admin/privacy-policy/{id}`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Privacy Policy updated successfully",
  "data": {
    "id": 2,
    "title": "Platform Privacy Policy v2.1 (Final Draft)",
    "content": "<h1>Privacy Policy</h1>...",
    "version": "2.1",
    "status": "DRAFT"
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

---

## 12. Support Helpline Settings

### `GET /api/v1/admin/support`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Support settings retrieved",
  "data": {
    "supportEmail": "support@apnavenue.com",
    "supportPhone": "+918001234567",
    "supportWhatsapp": "+918001234567",
    "supportHours": "9:00 AM - 9:00 PM (Mon-Sun)",
    "supportAddress": "123 Tech Park, MG Road, Bengaluru"
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `PUT /api/v1/admin/support`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Support settings updated",
  "data": {
    "supportEmail": "support@apnavenue.com",
    "supportPhone": "+918001234567",
    "supportWhatsapp": "+918001234567",
    "supportHours": "9:00 AM - 9:00 PM (Mon-Sun)",
    "supportAddress": "123 Tech Park, MG Road, Bengaluru"
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

---

## 13. Payment & Cancellation Policy Settings

### `GET /api/v1/payment-policies`
- **Auth:** Authenticated
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Payment policy retrieved",
  "data": {
    "advancePercent": 50,
    "minAdvanceAmount": 2000,
    "maxAdvanceAmount": 100000,
    "balanceDueHoursBeforeEvent": 72,
    "cancellationWindowHours": 168,
    "cancellationPenaltyPercent": 25
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `PUT /api/v1/payment-policies`
- **Auth:** `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Payment policy updated",
  "data": {
    "advancePercent": 50,
    "minAdvanceAmount": 2000,
    "maxAdvanceAmount": 100000,
    "balanceDueHoursBeforeEvent": 72,
    "cancellationWindowHours": 168,
    "cancellationPenaltyPercent": 25
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `GET /api/v1/facilities/{facilityId}/payment-policy`
- **Auth:** Authenticated
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Facility payment policy retrieved",
  "data": {
    "advancePercent": 40,
    "minAdvanceAmount": 5000,
    "maxAdvanceAmount": 150000,
    "balanceDueHoursBeforeEvent": 48,
    "cancellationWindowHours": 120,
    "cancellationPenaltyPercent": 20
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `PUT /api/v1/facilities/{facilityId}/payment-policy`
- **Auth:** `ROLE_ADMIN` / `ROLE_HALL_OWNER`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Facility payment policy updated",
  "data": {
    "advancePercent": 40,
    "minAdvanceAmount": 5000,
    "maxAdvanceAmount": 150000,
    "balanceDueHoursBeforeEvent": 48,
    "cancellationWindowHours": 120,
    "cancellationPenaltyPercent": 20
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

---

## 14. Refunds & Booking Overrides

### `POST /api/v1/refunds/{paymentId}`
- **Auth:** `ROLE_ADMIN` / `ROLE_HALL_OWNER`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Refund processed",
  "data": {
    "refundId": "rfnd_12345",
    "status": "SUCCESS",
    "amount": 5000
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `POST /api/v1/bookings/{id}/confirm`
- **Auth:** `ROLE_HALL_OWNER` / `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Booking confirmed",
  "data": {
    "id": "uuid",
    "status": "CONFIRMED"
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `POST /api/v1/bookings/{id}/reject`
- **Auth:** `ROLE_HALL_OWNER` / `ROLE_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Booking rejected",
  "data": {
    "id": "uuid",
    "status": "REJECTED"
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `POST /api/v1/bookings/{id}/status`
- **Auth:** `ROLE_HALL_OWNER` / `ROLE_ADMIN` *(also supports `PUT` and `PATCH`)*
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Booking status updated",
  "data": {
    "id": "uuid",
    "status": "CONFIRMED"
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

---

## 15. Fraud Reports

### `POST /api/v1/admin/fraud-reports`
- **Auth:** `ROLE_ADMIN`
- **Query:** `targetType` (`VENDOR` | `USER` | `FACILITY`), `targetId`, `reason`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Fraud report created",
  "data": {
    "id": "uuid"
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

---

## 16. Super Admin Help Center

### `GET /api/v1/super-admin/help/messages`
- **Auth:** `ROLE_SUPER_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Help messages retrieved successfully",
  "data": {
    "content": [
      {
        "id": "uuid",
        "userId": 10,
        "subject": "Payment issue",
        "message": "...",
        "status": "NEW",
        "createdAt": "2026-12-01T10:00:00Z"
      }
    ],
    "page": 0,
    "size": 20,
    "totalElements": 1,
    "totalPages": 1
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `GET /api/v1/super-admin/help/messages/{messageId}`
- **Auth:** `ROLE_SUPER_ADMIN`
- **Response (`200 OK`):** *(auto-transitions `NEW` $\rightarrow$ `READ`)*
```json
{
  "success": true,
  "message": "Help message retrieved successfully",
  "data": {
    "id": "uuid",
    "userId": 10,
    "subject": "Payment issue",
    "message": "...",
    "status": "READ",
    "createdAt": "2026-12-01T10:00:00Z"
  },
  "timestamp": "2026-12-02T05:15:00Z"
}
```

### `DELETE /api/v1/super-admin/help/messages/{messageId}`
- **Auth:** `ROLE_SUPER_ADMIN`
- **Response (`200 OK`):**
```json
{
  "success": true,
  "message": "Help message deleted successfully",
  "data": null,
  "timestamp": "2026-12-02T05:15:00Z"
}
```
