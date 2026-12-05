const fs = require("fs");
const path = require("path");

const ROOT = path.resolve(__dirname, "..");
const WED_ROOT = path.resolve(ROOT, "..");
const WORKSPACE_ROOT = path.resolve(WED_ROOT, "..");

const collection = {
  info: {
    name: "ApnaVenue — Admin APIs Collection",
    description: `# ApnaVenue / Marriage Hall Booking — Admin APIs Collection\n\nComprehensive Postman collection for all **Administrator**, **Super Administrator**, and **Platform Moderation** APIs across the Marriage Hall & Venue Booking platform.\n\n### 🔐 Authentication:\n- All endpoints use the collection-level variable \`{{adminToken}}\` (Bearer JWT).\n- To obtain a fresh admin token, simply execute the request in **00. Admin Authentication -> Admin Login**.\n- Pre-configured with default credentials: \`admin@example.com\` / \`Admin@123\`.\n\n### 📦 Coverage:\n- **00. Admin Authentication** (Login)\n- **01. Dashboard & Analytics** (Overview & Decisions Audit)\n- **02. User Management** (List, Create Staff, Edit, Block/Unblock, Delete)\n- **03. Vendor & KYC Management** (List, Document Inspection, Approve/Reject)\n- **04. Venue & Facility Approvals** (Inspection, Approve, Reject, Patch, Rating Pin/Unpin)\n- **05. Venue Content & Moderation Overrides** (Amenities, Facility Block/Unblock)\n- **06. Ratings & Reviews Moderation** (List, Seed, Edit, Approve, Reject, Delete)\n- **07. Platform Coupons Management** (Global Promo Code CRUD)\n- **08. App Feedback** (Feedback List)\n- **09. Platform FAQs Management** (Help Center FAQ CRUD)\n- **10. Contact Us Inquiries** (Customer Leads & Deletion)\n- **11. Privacy Policy Management** (List, Draft & Update)\n- **12. Support Helpline Settings** (Customer Care Phone, Email, WhatsApp, Address)\n- **13. Payment & Cancellation Policy Settings** (Global Marketplace Defaults & Venue Overrides)\n- **14. Refunds & Booking Overrides** (Partial/Full Refund & Admin Decision Overrides)\n- **15. Fraud Reports** (Create Fraud Flag)\n- **16. Super Admin Help Center** (Support Message Queue, Inspection & Deletion)\n\n### 🧪 Dynamic Test Variables:\nTest scripts automatically parse response envelopes and set variables (\`{{userId}}\`, \`{{vendorId}}\`, \`{{facilityId}}\`, \`{{couponId}}\`, \`{{reviewId}}\`, \`{{feedbackId}}\`, \`{{faqId}}\`, \`{{contactUsId}}\`, etc.) to allow continuous, chained testing out of the box.`,
    schema: "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"
  },
  auth: {
    type: "bearer",
    bearer: [
      {
        key: "token",
        value: "{{adminToken}}",
        type: "string"
      }
    ]
  },
  event: [
    {
      listen: "prerequest",
      script: {
        type: "text/javascript",
        exec: [
          "// Ensure default collection variables are present",
          "if (!pm.collectionVariables.get('baseUrl')) {",
          "    pm.collectionVariables.set('baseUrl', 'http://localhost:8080');",
          "}",
          "if (!pm.collectionVariables.get('adminEmail')) {",
          "    pm.collectionVariables.set('adminEmail', 'admin@example.com');",
          "}",
          "if (!pm.collectionVariables.get('adminPassword')) {",
          "    pm.collectionVariables.set('adminPassword', 'Admin@123');",
          "}"
        ]
      }
    }
  ],
  variable: [
    { key: "baseUrl", value: "http://localhost:8080", type: "string" },
    { key: "adminEmail", value: "admin@example.com", type: "string" },
    { key: "adminPassword", value: "Admin@123", type: "string" },
    { key: "adminToken", value: "", type: "string" },
    { key: "refreshToken", value: "", type: "string" },
    { key: "userId", value: "1", type: "string" },
    { key: "vendorId", value: "1", type: "string" },
    { key: "facilityId", value: "", type: "string" },
    { key: "reviewId", value: "", type: "string" },
    { key: "couponId", value: "", type: "string" },
    { key: "feedbackId", value: "", type: "string" },
    { key: "faqId", value: "", type: "string" },
    { key: "contactUsId", value: "", type: "string" },
    { key: "policyId", value: "", type: "string" },
    { key: "paymentId", value: "", type: "string" },
    { key: "bookingId", value: "", type: "string" },
    { key: "fraudReportId", value: "", type: "string" },
    { key: "messageId", value: "", type: "string" },
    { key: "amenityId", value: "1", type: "string" }
  ],
  item: []
};

// Helper to generate a request item
function makeReq(options) {
  const {
    name,
    method,
    urlPath,
    queryParams = [],
    pathVariables = [],
    body = null,
    description = "",
    noAuth = false,
    testScript = ""
  } = options;

  const segs = urlPath.replace(/^\//, "").split("/").map(s => {
    if (s.startsWith(":")) return s;
    return s;
  });

  let rawUrl = "{{baseUrl}}/" + urlPath.replace(/^\//, "");
  if (queryParams.length > 0) {
    const qStr = queryParams.map(q => `${q.key}=${encodeURIComponent(q.value)}`).join("&");
    rawUrl += "?" + qStr;
  }

  const urlObj = {
    raw: rawUrl,
    host: ["{{baseUrl}}"],
    path: segs
  };

  if (queryParams.length > 0) {
    urlObj.query = queryParams.map(q => ({
      key: q.key,
      value: q.value,
      description: q.description || ""
    }));
  }

  if (pathVariables.length > 0) {
    urlObj.variable = pathVariables.map(v => ({
      key: v.key,
      value: v.value,
      description: v.description || ""
    }));
  }

  const headers = [];
  if (body) {
    headers.push({
      key: "Content-Type",
      value: "application/json"
    });
  }

  const reqItem = {
    name,
    request: {
      method,
      header: headers,
      url: urlObj,
      description
    },
    response: []
  };

  if (noAuth) {
    reqItem.request.auth = { type: "noauth" };
  }

  if (body) {
    reqItem.request.body = {
      mode: "raw",
      raw: JSON.stringify(body, null, 2),
      options: {
        raw: {
          language: "json"
        }
      }
    };
  }

  const defaultTest = [
    "pm.test(\"Status code is 200 or 201\", function () {",
    "    pm.expect(pm.response.code).to.be.oneOf([200, 201, 204]);",
    "});",
    "if (pm.response.code !== 204 && pm.response.headers.get(\"Content-Type\") && pm.response.headers.get(\"Content-Type\").includes(\"application/json\")) {",
    "    const b = pm.response.json();",
    "    pm.test(\"Response has success flag\", function () {",
    "        pm.expect(b).to.have.property(\"success\");",
    "    });",
    "}"
  ];

  let execLines = defaultTest;
  if (testScript) {
    execLines = [testScript, ...defaultTest];
  }

  reqItem.event = [
    {
      listen: "test",
      script: {
        type: "text/javascript",
        exec: execLines
      }
    }
  ];

  return reqItem;
}

// 00. Admin Authentication
const authFolder = {
  name: "00. Admin Authentication",
  item: [
    makeReq({
      name: "Admin Login (Get & Store adminToken)",
      method: "POST",
      urlPath: "api/v1/auth/login",
      body: {
        identifier: "{{adminEmail}}",
        password: "{{adminPassword}}"
      },
      noAuth: true,
      description: "Logs in with seeded admin credentials (admin@example.com / Admin@123). Automatically captures and saves `adminToken` in collection variables for all subsequent requests.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    if (res && res.data && res.data.accessToken) {",
        "        pm.collectionVariables.set('adminToken', res.data.accessToken);",
        "        if (res.data.refreshToken) pm.collectionVariables.set('refreshToken', res.data.refreshToken);",
        "        console.log('✅ adminToken captured and saved successfully.');",
        "    }",
        "}"
      ].join("\n")
    })
  ]
};

// 01. Dashboard & Analytics
const dashboardFolder = {
  name: "01. Dashboard & Analytics",
  item: [
    makeReq({
      name: "Get Dashboard Overview",
      method: "GET",
      urlPath: "api/v1/admin/dashboard",
      description: "Admin overview metrics: Total Registered Users, Total Hotels, Total Marriage Halls, Total Bookings, and Gross Revenue.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    pm.test('Contains platform overview metrics', function() {",
        "        pm.expect(res.data).to.have.property('totalUsers');",
        "        pm.expect(res.data).to.have.property('totalBookings');",
        "    });",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Decision Analytics & Audit Stats",
      method: "GET",
      urlPath: "api/v1/admin/analytics/decisions",
      queryParams: [
        { key: "entity", value: "booking", description: "Filter by entity: booking or facility" },
        { key: "from", value: "2026-01-01", description: "Start date (YYYY-MM-DD)" },
        { key: "until", value: "2026-12-31", description: "End date (YYYY-MM-DD)" }
      ],
      description: "Admin approval, rejection, and decision trends for operational auditing."
    })
  ]
};

// 02. User Management
const userFolder = {
  name: "02. User Management",
  item: [
    makeReq({
      name: "List Users (Filtered & Paginated)",
      method: "GET",
      urlPath: "api/v1/admin/users",
      queryParams: [
        { key: "page", value: "0", description: "Page number (0-indexed)" },
        { key: "size", value: "20", description: "Number of users per page" },
        { key: "search", value: "", description: "Search query for name, email or phone" },
        { key: "role", value: "", description: "Filter by role e.g. ROLE_CUSTOMER, ROLE_HALL_OWNER" },
        { key: "status", value: "", description: "Filter by status: ACTIVE, INACTIVE, SUSPENDED" }
      ],
      description: "Retrieves a paginated list of all platform accounts.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    const items = res.data && (res.data.content || res.data.items || res.data);",
        "    if (Array.isArray(items) && items.length > 0) {",
        "        pm.collectionVariables.set('userId', items[0].id);",
        "        console.log('Stored sample userId:', items[0].id);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Create User / Staff (Direct Provisioning)",
      method: "POST",
      urlPath: "api/v1/admin/users",
      body: {
        fullName: "Rahul Staff Admin",
        email: "staff+test@apnavenue.com",
        phoneNumber: "+919876500001",
        password: "Password@123",
        role: "ROLE_STAFF"
      },
      description: "Provisions an already verified staff or admin account directly without requiring OTP email verification.",
      testScript: [
        "if (pm.response.code === 200 || pm.response.code === 201) {",
        "    const res = pm.response.json();",
        "    if (res.data && res.data.id) {",
        "        pm.collectionVariables.set('userId', res.data.id);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Update User Details & Status",
      method: "PUT",
      urlPath: "api/v1/admin/users/:id",
      pathVariables: [
        { key: "id", value: "{{userId}}", description: "User ID to update" }
      ],
      body: {
        fullName: "Rahul Sharma Senior Lead",
        status: "ACTIVE"
      },
      description: "Modifies user profile details or switches account status between ACTIVE, INACTIVE, SUSPENDED."
    }),
    makeReq({
      name: "Block / Unblock User or Listing",
      method: "POST",
      urlPath: "api/v1/admin/block",
      body: {
        id: "{{userId}}",
        type: "user",
        action: "BLOCK",
        reason: "Suspicious fraudulent booking activity"
      },
      description: "Explicitly blocks or unblocks a user or venue listing. Set `action` to `BLOCK` or `UNBLOCK`. Supports `type`: `user`, `HOTEL`, `HALL` (or `MARRIAGE_HALL`). For users, `id` (string) or `userId` (integer) is accepted; for facilities, `id` must be the facility UUID."
    }),
    makeReq({
      name: "Delete User Account",
      method: "DELETE",
      urlPath: "api/v1/admin/users/:id",
      pathVariables: [
        { key: "id", value: "{{userId}}", description: "User ID to delete" }
      ],
      description: "Permanently deletes a user account from the database (returns 409 Conflict if the user has existing bookings, payments, or related records)."
    })
  ]
};

// 03. Vendor & KYC Management
const vendorFolder = {
  name: "03. Vendor & KYC Management",
  item: [
    makeReq({
      name: "List Vendors & KYC Status",
      method: "GET",
      urlPath: "api/v1/admin/vendors",
      queryParams: [
        { key: "status", value: "PENDING", description: "KYC status: PENDING, APPROVED, REJECTED" },
        { key: "search", value: "", description: "Search by business name, owner name or phone" },
        { key: "page", value: "0", description: "Page number" },
        { key: "size", value: "20", description: "Page size" }
      ],
      description: "Lists registered venue vendors along with their KYC verification states.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    const items = res.data && (res.data.content || res.data.items || res.data);",
        "    if (Array.isArray(items) && items.length > 0) {",
        "        pm.collectionVariables.set('vendorId', items[0].id || items[0].userId);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Get Vendor Details & KYC Documents",
      method: "GET",
      urlPath: "api/v1/admin/vendors/:vendorId",
      pathVariables: [
        { key: "vendorId", value: "{{vendorId}}", description: "Vendor ID" }
      ],
      description: "Detailed view of vendor profile, tax identifiers (GST/PAN), and uploaded identity documents."
    }),
    makeReq({
      name: "Approve Vendor KYC",
      method: "POST",
      urlPath: "api/v1/admin/vendors/:vendorId/kyc/approve",
      pathVariables: [
        { key: "vendorId", value: "{{vendorId}}", description: "Vendor ID" }
      ],
      body: {
        notes: "All identity and tax documents verified successfully"
      },
      description: "Approves vendor KYC application and unlocks facility publication permissions."
    }),
    makeReq({
      name: "Reject Vendor KYC",
      method: "POST",
      urlPath: "api/v1/admin/vendors/:vendorId/kyc/reject",
      queryParams: [
        { key: "reason", value: "Document unreadable", description: "Rejection explanation" }
      ],
      pathVariables: [
        { key: "vendorId", value: "{{vendorId}}", description: "Vendor ID" }
      ],
      body: {
        reason: "GST document was blurry and expired. Please upload valid certificate."
      },
      description: "Rejects vendor KYC application with explicit remarks and notifies the vendor."
    })
  ]
};

// 04. Venue & Facility Approvals
const facilityFolder = {
  name: "04. Venue & Facility Approvals",
  item: [
    makeReq({
      name: "List Facilities (All Statuses)",
      method: "GET",
      urlPath: "api/v1/admin/facilities",
      queryParams: [
        { key: "type", value: "", description: "Filter by type: MARRIAGE_HALL or HOTEL" },
        { key: "status", value: "PENDING", description: "Filter by status: PENDING, APPROVED, REJECTED, BLOCKED" },
        { key: "search", value: "", description: "Search by venue name or city" },
        { key: "page", value: "0", description: "Page number" },
        { key: "size", value: "20", description: "Page size" }
      ],
      description: "Lists facilities across all moderation statuses.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    const items = res.data && (res.data.content || res.data.items || res.data);",
        "    if (Array.isArray(items) && items.length > 0) {",
        "        pm.collectionVariables.set('facilityId', items[0].id);",
        "        console.log('Stored sample facilityId:', items[0].id);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Get Single-Call Full Venue Overview",
      method: "GET",
      urlPath: "api/v1/admin/facilities/:id",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" }
      ],
      description: "Comprehensive single-call view of the venue: base record, packages, pricing rules, amenities, images, reviews, and owner details, even if unpublished."
    }),
    makeReq({
      name: "Approve Facility for Public Listing",
      method: "POST",
      urlPath: "api/v1/admin/facilities/:id/approve",
      queryParams: [
        { key: "status", value: "APPROVED", description: "Status to apply: APPROVED or REJECTED" }
      ],
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" }
      ],
      description: "Marks a facility listing as APPROVED so it is visible in public searches."
    }),
    makeReq({
      name: "Reject / Block Facility Listing",
      method: "POST",
      urlPath: "api/v1/admin/facilities/:id/approve",
      queryParams: [
        { key: "status", value: "REJECTED", description: "Status: REJECTED or BLOCKED" }
      ],
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" }
      ],
      description: "Rejects or blocks a facility listing and notifies the venue owner."
    }),
    makeReq({
      name: "Partial Update Facility Fields (PATCH)",
      method: "PATCH",
      urlPath: "api/v1/admin/facilities/:id",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" }
      ],
      body: {
        name: "Grand Royal Palace & Convention Center",
        contactPhone: "+919876543210",
        contactEmail: "palace@example.com",
        website: "https://grandroyalpalace.example.com",
        basePricePerDay: 125000,
        discountPercent: 10,
        discountLabel: "Festive Special",
        isFeatured: true,
        status: "APPROVED"
      },
      description: "Granularly updates selected fields on a venue without overwriting unspecified values."
    }),
    makeReq({
      name: "Pin Manual / Imported Venue Rating",
      method: "PUT",
      urlPath: "api/v1/admin/facilities/:id/rating",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" }
      ],
      body: {
        avgRating: 4.5,
        reviewCount: 180
      },
      description: "Pins an imported rating for venues migrated from external sources so initial user reviews do not overwrite the reputation score."
    }),
    makeReq({
      name: "Unpin Rating (Restore Auto Recalculation)",
      method: "DELETE",
      urlPath: "api/v1/admin/facilities/:id/rating",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" }
      ],
      description: "Clears pinned rating flag and recomputes the venue's average rating dynamically from platform review rows."
    })
  ]
};

// 05. Venue Content & Moderation Overrides
const contentFolder = {
  name: "05. Venue Content & Moderation Overrides",
  item: [
    makeReq({
      name: "Attach Amenity to Facility",
      method: "POST",
      urlPath: "api/v1/facilities/:id/amenities/:amenityId",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" },
        { key: "amenityId", value: "{{amenityId}}", description: "Amenity ID" }
      ],
      description: "Attaches an amenity tag (e.g. AC, Parking, Catering) to a venue."
    }),
    makeReq({
      name: "Remove Amenity from Facility",
      method: "DELETE",
      urlPath: "api/v1/facilities/:id/amenities/:amenityId",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" },
        { key: "amenityId", value: "{{amenityId}}", description: "Amenity ID" }
      ],
      description: "Detaches an amenity tag from a venue."
    }),
    makeReq({
      name: "Block Facility Listing",
      method: "POST",
      urlPath: "api/v1/facilities/:id/block",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" }
      ],
      description: "Blocks a facility listing (sets status to BLOCKED; returns 409 if already BLOCKED)."
    }),
    makeReq({
      name: "Unblock Facility Listing (Admin Only)",
      method: "POST",
      urlPath: "api/v1/facilities/:id/unblock",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" }
      ],
      description: "Unblocks a BLOCKED facility listing back to APPROVED (ROLE_ADMIN only)."
    })
  ]
};

// 06. Ratings & Reviews Moderation
const reviewFolder = {
  name: "06. Ratings & Reviews Moderation",
  item: [
    makeReq({
      name: "List Reviews for Moderation",
      method: "GET",
      urlPath: "api/v1/admin/reviews",
      queryParams: [
        { key: "status", value: "PENDING", description: "Filter: PENDING, APPROVED, REJECTED" },
        { key: "facilityId", value: "", description: "Optional filter by facility UUID" },
        { key: "page", value: "0", description: "Page number" },
        { key: "size", value: "20", description: "Page size" }
      ],
      description: "Lists customer reviews awaiting moderation.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    const items = res.data && (res.data.content || res.data.items || res.data);",
        "    if (Array.isArray(items) && items.length > 0) {",
        "        pm.collectionVariables.set('reviewId', items[0].id);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Admin Seed Review Creation",
      method: "POST",
      urlPath: "api/v1/admin/reviews",
      body: {
        facilityId: "{{facilityId}}",
        rating: 5,
        title: "Spectacular Ambience and Impeccable Service",
        comment: "Hosted a family reception here. The banquet halls were spotless, catering was authentic and staff was courteous."
      },
      description: "Directly publishes a seed review without requiring a confirmed customer booking ID.",
      testScript: [
        "if (pm.response.code === 200 || pm.response.code === 201) {",
        "    const res = pm.response.json();",
        "    if (res.data && res.data.id) {",
        "        pm.collectionVariables.set('reviewId', res.data.id);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Update Review Text & Rating",
      method: "PUT",
      urlPath: "api/v1/admin/reviews/:id",
      pathVariables: [
        { key: "id", value: "{{reviewId}}", description: "Review ID" }
      ],
      body: {
        facilityId: "{{facilityId}}",
        rating: 4,
        title: "Very Good Venue with Pleasant Decor",
        comment: "Excellent atmosphere; parking area was well organized."
      },
      description: "Modifies offensive wording, typos, or corrected ratings."
    }),
    makeReq({
      name: "Approve Review",
      method: "PATCH",
      urlPath: "api/v1/admin/reviews/:id/approve",
      pathVariables: [
        { key: "id", value: "{{reviewId}}", description: "Review ID" }
      ],
      description: "Approves review so it is visible publicly on the facility page."
    }),
    makeReq({
      name: "Reject Review",
      method: "PATCH",
      urlPath: "api/v1/admin/reviews/:id/reject",
      pathVariables: [
        { key: "id", value: "{{reviewId}}", description: "Review ID" }
      ],
      description: "Hides spam or inappropriate reviews from public view."
    }),
    makeReq({
      name: "Delete Review Permanently",
      method: "DELETE",
      urlPath: "api/v1/admin/reviews/:id",
      pathVariables: [
        { key: "id", value: "{{reviewId}}", description: "Review ID" }
      ],
      description: "Permanently removes a spam review row."
    })
  ]
};

// 07. Platform Coupons Management
const couponFolder = {
  name: "07. Platform Coupons Management",
  item: [
    makeReq({
      name: "List Platform Coupons",
      method: "GET",
      urlPath: "api/v1/admin/coupons",
      description: "Lists all global platform promotional coupons created by administrators.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    const items = res.data && (res.data.content || res.data.items || res.data);",
        "    if (Array.isArray(items) && items.length > 0) {",
        "        pm.collectionVariables.set('couponId', items[0].id);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Create Platform Coupon",
      method: "POST",
      urlPath: "api/v1/admin/coupons",
      body: {
        code: "DIWALI2026",
        description: "Diwali Festive Season Platform Bonanza",
        discountType: "PERCENTAGE",
        discountValue: 15,
        maxDiscount: 5000,
        minBookingAmount: 25000,
        validFrom: "2026-10-01T00:00:00Z",
        validUntil: "2026-12-31T23:59:59Z",
        usageLimit: 500
      },
      description: "Generates a platform-wide promotional discount code applicable across all venues.",
      testScript: [
        "if (pm.response.code === 200 || pm.response.code === 201) {",
        "    const res = pm.response.json();",
        "    if (res.data && res.data.id) {",
        "        pm.collectionVariables.set('couponId', res.data.id);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Update Platform Coupon",
      method: "PUT",
      urlPath: "api/v1/admin/coupons/:id",
      pathVariables: [
        { key: "id", value: "{{couponId}}", description: "Coupon ID" }
      ],
      body: {
        code: "DIWALI2026",
        description: "Updated Festive Bonanza with Increased Limit",
        discountType: "PERCENTAGE",
        discountValue: 20,
        maxDiscount: 7500,
        minBookingAmount: 30000,
        usageLimit: 1000
      },
      description: "Updates discount terms, minimum spend, or validity window."
    }),
    makeReq({
      name: "Delete Platform Coupon",
      method: "DELETE",
      urlPath: "api/v1/admin/coupons/:id",
      pathVariables: [
        { key: "id", value: "{{couponId}}", description: "Coupon ID" }
      ],
      description: "Deactivates and removes an administrative coupon."
    })
  ]
};

// 08. App Feedback
const feedbackFolder = {
  name: "08. App Feedback",
  item: [
    makeReq({
      name: "List App Feedback",
      method: "GET",
      urlPath: "api/admin/feedback",
      queryParams: [
        { key: "page", value: "0", description: "Page number" },
        { key: "size", value: "20", description: "Page size" },
        { key: "status", value: "", description: "Filter: NEW, RESOLVED, INVESTIGATING" },
        { key: "rating", value: "", description: "Filter by star rating (1-5)" },
        { key: "search", value: "", description: "Search query in feedback text" },
        { key: "sort", value: "created_at,desc", description: "Sort column and direction" }
      ],
      description: "Lists feedback, bugs, and app rating submissions from users.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    const items = res.data && (res.data.content || res.data.items || res.data);",
        "    if (Array.isArray(items) && items.length > 0) {",
        "        pm.collectionVariables.set('feedbackId', items[0].id);",
        "    }",
        "}"
      ].join("\n")
    })
  ]
};

// 09. Platform FAQs Management
const faqFolder = {
  name: "09. Platform FAQs Management",
  item: [
    makeReq({
      name: "List FAQs (Admin)",
      method: "GET",
      urlPath: "api/v1/admin/faqs",
      queryParams: [
        { key: "page", value: "0", description: "Page index" },
        { key: "size", value: "20", description: "Page size" }
      ],
      description: "Fetches all platform FAQs for administrative management.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    const items = res.data && (res.data.content || res.data.items || res.data);",
        "    if (Array.isArray(items) && items.length > 0) {",
        "        pm.collectionVariables.set('faqId', items[0].id);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Create Platform FAQ",
      method: "POST",
      urlPath: "api/v1/admin/faqs",
      body: {
        question: "How do advance payments and token deposits work?",
        answer: "<p>When booking a hall, customers pay an advance deposit set by the venue policy. The remaining balance is payable prior to check-in as stipulated in your agreement.</p>",
        displayOrder: 1,
        isActive: true
      },
      description: "Creates a new FAQ question and rich HTML answer.",
      testScript: [
        "if (pm.response.code === 200 || pm.response.code === 201) {",
        "    const res = pm.response.json();",
        "    if (res.data && res.data.id) {",
        "        pm.collectionVariables.set('faqId', res.data.id);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Get FAQ by ID",
      method: "GET",
      urlPath: "api/v1/admin/faqs/:faqId",
      pathVariables: [
        { key: "faqId", value: "{{faqId}}", description: "FAQ ID" }
      ],
      description: "Inspects a single FAQ record."
    }),
    makeReq({
      name: "Update FAQ",
      method: "PUT",
      urlPath: "api/v1/admin/faqs/:faqId",
      pathVariables: [
        { key: "faqId", value: "{{faqId}}", description: "FAQ ID" }
      ],
      body: {
        question: "How do advance payments and token deposits work?",
        answer: "<p>Updated policy: Customers pay a secure advance deposit via UPI, Card, or Netbanking. The balance is due 72 hours prior to the event date.</p>",
        displayOrder: 1,
        isActive: true
      },
      description: "Updates FAQ content, display priority sequence, or active visibility."
    }),
    makeReq({
      name: "Delete FAQ",
      method: "DELETE",
      urlPath: "api/v1/admin/faqs/:faqId",
      pathVariables: [
        { key: "faqId", value: "{{faqId}}", description: "FAQ ID" }
      ],
      description: "Removes an obsolete FAQ record."
    })
  ]
};

// 10. Contact Us Inquiries
const contactFolder = {
  name: "10. Contact Us Inquiries",
  item: [
    makeReq({
      name: "List Inquiries",
      method: "GET",
      urlPath: "api/v1/contact-us",
      queryParams: [
        { key: "page", value: "0", description: "Page number" },
        { key: "size", value: "20", description: "Page size" },
        { key: "status", value: "OPEN", description: "Filter: OPEN, RESOLVED, IN_PROGRESS" }
      ],
      description: "Lists incoming inquiries, partnership requests, and customer leads from the Contact Us form.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    const items = res.data && (res.data.content || res.data.items || res.data);",
        "    if (Array.isArray(items) && items.length > 0) {",
        "        pm.collectionVariables.set('contactUsId', items[0].id);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Get Inquiry by ID",
      method: "GET",
      urlPath: "api/v1/contact-us/:id",
      pathVariables: [
        { key: "id", value: "{{contactUsId}}", description: "Inquiry ID" }
      ],
      description: "Fetches full details of a customer contact submission."
    }),
    makeReq({
      name: "Delete Inquiry",
      method: "DELETE",
      urlPath: "api/v1/contact-us/:id",
      pathVariables: [
        { key: "id", value: "{{contactUsId}}", description: "Inquiry ID" }
      ],
      description: "Soft deletes spam or obsolete contact inquiries."
    })
  ]
};

// 11. Privacy Policy Management
const policyFolder = {
  name: "11. Privacy Policy Management",
  item: [
    makeReq({
      name: "List Privacy Policy Versions",
      method: "GET",
      urlPath: "api/admin/privacy-policy",
      description: "Lists all historical, active, and drafted privacy policy versions.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    const items = res.data && (res.data.content || res.data.items || res.data);",
        "    if (Array.isArray(items) && items.length > 0) {",
        "        pm.collectionVariables.set('policyId', items[0].id);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Draft New Privacy Policy Version",
      method: "POST",
      urlPath: "api/admin/privacy-policy",
      body: {
        title: "Platform Privacy Policy v2.1",
        content: "<h1>Privacy Policy v2.1</h1><p>We collect only essential booking data to facilitate venue reservation, payment processing, and SMS confirmations.</p>"
      },
      description: "Drafts a new privacy policy revision.",
      testScript: [
        "if (pm.response.code === 200 || pm.response.code === 201) {",
        "    const res = pm.response.json();",
        "    if (res.data && res.data.id) {",
        "        pm.collectionVariables.set('policyId', res.data.id);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Update Policy Draft Content",
      method: "PUT",
      urlPath: "api/admin/privacy-policy/:id",
      pathVariables: [
        { key: "id", value: "{{policyId}}", description: "Policy ID" }
      ],
      body: {
        title: "Platform Privacy Policy v2.1 (Final Draft)",
        content: "<h1>Privacy Policy v2.1</h1><p>Comprehensive terms explaining encrypted customer data storage and payment gateway handling.</p>"
      },
      description: "Edits policy draft text before publication."
    })
  ]
};

// 12. Support Helpline Settings
const supportFolder = {
  name: "12. Customer Support Helpline Settings",
  item: [
    makeReq({
      name: "Get Support Helpline Settings",
      method: "GET",
      urlPath: "api/v1/admin/support",
      description: "Retrieves official support contact channels (Email, Phone, WhatsApp, Operational Hours, and Physical Address) displayed in mobile apps."
    }),
    makeReq({
      name: "Update Support Helpline Settings",
      method: "PUT",
      urlPath: "api/v1/admin/support",
      body: {
        supportEmail: "support@apnavenue.com",
        supportPhone: "+918001234567",
        supportWhatsapp: "+918001234567",
        supportHours: "9:00 AM - 9:00 PM (Mon-Sun)",
        supportAddress: "123 Tech Park, MG Road, Bengaluru, Karnataka, 560001"
      },
      description: "Live-updates support contact details across the platform."
    })
  ]
};

// 13. Payment & Cancellation Policy Settings
const paymentPolicyFolder = {
  name: "13. Payment & Cancellation Policy Settings",
  item: [
    makeReq({
      name: "Get Default Platform Payment Policy",
      method: "GET",
      urlPath: "api/v1/payment-policies",
      description: "Retrieves the marketplace default policy for booking deposits and cancellation windows."
    }),
    makeReq({
      name: "Set Platform Default Payment Policy",
      method: "PUT",
      urlPath: "api/v1/payment-policies",
      body: {
        advancePercent: 50,
        minAdvanceAmount: 2000,
        maxAdvanceAmount: 100000,
        balanceDueHoursBeforeEvent: 72,
        cancellationWindowHours: 168,
        cancellationPenaltyPercent: 25
      },
      description: "Configures default booking advance %, minimum/maximum advance caps, and cancellation refund penalties across all venues."
    }),
    makeReq({
      name: "Get Venue Specific Payment Policy",
      method: "GET",
      urlPath: "api/v1/facilities/:facilityId/payment-policy",
      pathVariables: [
        { key: "facilityId", value: "{{facilityId}}", description: "Facility UUID" }
      ],
      description: "Reads custom payment and cancellation policy rules assigned to a specific venue."
    }),
    makeReq({
      name: "Set Venue Payment Policy Override",
      method: "PUT",
      urlPath: "api/v1/facilities/:facilityId/payment-policy",
      pathVariables: [
        { key: "facilityId", value: "{{facilityId}}", description: "Facility UUID" }
      ],
      body: {
        advancePercent: 40,
        minAdvanceAmount: 5000,
        maxAdvanceAmount: 150000,
        balanceDueHoursBeforeEvent: 48,
        cancellationWindowHours: 120,
        cancellationPenaltyPercent: 20
      },
      description: "Overrides default marketplace payment terms for a specific facility."
    })
  ]
};

// 14. Refunds & Booking Overrides
const refundBookingFolder = {
  name: "14. Refunds & Booking Overrides",
  item: [
    makeReq({
      name: "Initiate Payment Refund",
      method: "POST",
      urlPath: "api/v1/refunds/:paymentId",
      pathVariables: [
        { key: "paymentId", value: "{{paymentId}}", description: "Payment ID to refund" }
      ],
      body: {
        amount: 5000,
        reason: "Customer cancellation as per policy"
      },
      description: "Initiates partial or full refunds against a confirmed payment transaction."
    }),
    makeReq({
      name: "Admin Override: Confirm Booking",
      method: "POST",
      urlPath: "api/v1/bookings/:id/confirm",
      pathVariables: [
        { key: "id", value: "{{bookingId}}", description: "Booking UUID" }
      ],
      body: {
        type: "confirm",
        reason: "Admin verified venue availability with venue manager directly."
      },
      description: "Allows an administrator to manually override and confirm a customer booking."
    }),
    makeReq({
      name: "Admin Override: Reject Booking",
      method: "POST",
      urlPath: "api/v1/bookings/:id/reject",
      pathVariables: [
        { key: "id", value: "{{bookingId}}", description: "Booking UUID" }
      ],
      body: {
        reason: "Venue has an offline conflict on the requested date."
      },
      description: "Allows an administrator to reject a booking in dispute and trigger refund processing."
    }),
    makeReq({
      name: "Update Booking Status (Status API)",
      method: "POST",
      urlPath: "api/v1/bookings/:id/status",
      pathVariables: [
        { key: "id", value: "{{bookingId}}", description: "Booking UUID" }
      ],
      body: {
        type: "confirm",
        reason: "Admin status review passed."
      },
      description: "Alternative status transition endpoint supporting confirm or reject actions."
    })
  ]
};

// 15. Fraud Reports
const fraudFolder = {
  name: "15. Fraud Reports",
  item: [
    makeReq({
      name: "Create Fraud Report Flag",
      method: "POST",
      urlPath: "api/v1/admin/fraud-reports",
      queryParams: [
        { key: "targetType", value: "VENDOR", description: "Target entity type: VENDOR, USER, FACILITY" },
        { key: "targetId", value: "{{vendorId}}", description: "ID or UUID of target" },
        { key: "reason", value: "Suspicious activity pattern and fake listing complaints", description: "Investigation reason" }
      ],
      description: "Logs an internal fraud alert against a suspicious account, booking, or facility.",
      testScript: [
        "if (pm.response.code === 200 || pm.response.code === 201) {",
        "    const res = pm.response.json();",
        "    if (res.data && res.data.id) {",
        "        pm.collectionVariables.set('fraudReportId', res.data.id);",
        "    }",
        "}"
      ].join("\n")
    })
  ]
};

// 16. Super Admin Help Center
const superAdminFolder = {
  name: "16. Super Admin Help Center",
  item: [
    makeReq({
      name: "List Support Messages",
      method: "GET",
      urlPath: "api/v1/super-admin/help/messages",
      queryParams: [
        { key: "limit", value: "20", description: "Items per page" },
        { key: "page", value: "0", description: "Page number" },
        { key: "status", value: "NEW", description: "Filter by status: NEW or READ" },
        { key: "sort", value: "created_at", description: "Sort column" },
        { key: "order", value: "desc", description: "Sort order: asc or desc" }
      ],
      description: "Lists inbound Help Center support tickets submitted by customers.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    const items = res.data && (res.data.content || res.data.items || res.data);",
        "    if (Array.isArray(items) && items.length > 0) {",
        "        pm.collectionVariables.set('messageId', items[0].id);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Get Support Message by ID",
      method: "GET",
      urlPath: "api/v1/super-admin/help/messages/:messageId",
      pathVariables: [
        { key: "messageId", value: "{{messageId}}", description: "Help message ID" }
      ],
      description: "Inspects inquiry details and automatically transitions status from NEW to READ."
    }),
    makeReq({
      name: "Delete Support Message",
      method: "DELETE",
      urlPath: "api/v1/super-admin/help/messages/:messageId",
      pathVariables: [
        { key: "messageId", value: "{{messageId}}", description: "Help message ID" }
      ],
      description: "Soft deletes a customer inquiry from the Help Center queue."
    })
  ]
};

// Assemble collection
collection.item = [
  authFolder,
  dashboardFolder,
  userFolder,
  vendorFolder,
  facilityFolder,
  contentFolder,
  reviewFolder,
  couponFolder,
  feedbackFolder,
  faqFolder,
  contactFolder,
  policyFolder,
  supportFolder,
  paymentPolicyFolder,
  refundBookingFolder,
  fraudFolder,
  superAdminFolder
];

const totalRequests = collection.item.reduce((acc, f) => acc + f.item.length, 0);
console.log(`Generated collection with ${collection.item.length} folders and ${totalRequests} admin endpoints.`);

// Write to files
const outVenue = path.join(WORKSPACE_ROOT, "admin_postman_collection.json");
const outWed = path.join(ROOT, "admin_postman_collection.json");

const jsonStr = JSON.stringify(collection, null, 2);
fs.writeFileSync(outVenue, jsonStr, "utf8");
fs.writeFileSync(outWed, jsonStr, "utf8");

console.log("Successfully wrote:");
console.log(" - " + outVenue);
console.log(" - " + outWed);
