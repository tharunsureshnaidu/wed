const fs = require("fs");
const path = require("path");

const ROOT = path.resolve(__dirname, "..");
const WED_ROOT = path.resolve(ROOT, "..");
const WORKSPACE_ROOT = path.resolve(WED_ROOT, "..");

const collection = {
  info: {
    name: "ApnaVenue — Vendor / Owner APIs Collection",
    description: `# ApnaVenue / Marriage Hall Booking — Vendor & Hall Owner APIs Collection\n\nPostman collection for all **Vendor / Hall Owner** (\`ROLE_HALL_OWNER\`) APIs verified against the Go backend.\n\n### 🔐 Authentication & RBAC:\n- All protected endpoints use \`{{vendorToken}}\` (Bearer JWT).\n- Run **00. Vendor Authentication -> Portal Login (RBAC Permissions & Vendor Summary)** or **Vendor Login** to capture \`{{vendorToken}}\` and \`{{refreshToken}}\` automatically.\n\n### 📦 Coverage:\n- **00. Vendor Authentication & Account Recovery** (Register, Verify OTP, Resend OTP, Login, Portal Login, Portal Access, Refresh, Logout, Forgot/Reset Password)\n- **01. Vendor Profile, KYC & Dashboard** (Dashboard, Profile, KYC, Bank Account, Properties)\n- **02. Facilities — Marriage Halls & Hotels** (My Facilities, Create, Detail, Update, Delete, Block)\n- **03. Policies, Cancellation, Events, Amenities & FAQs**\n- **04. Facility Media — Images & Videos** (Multipart Upload, Reorder, Set Cover, Delete)\n- **05. Facility Payment Policy** (Get & Update Venue Payment Policy)\n- **06. Owner Bookings & Refunds** (List, Detail, Unified Status, Acknowledge, Refund, Sync Refund)\n- **07. Owner Quotes & Negotiations** (List, Stats, Detail, Reply, Accept, Reject, Messages, Attachments)\n- **08. Vendor Coupons** (Vendor-scoped Coupon CRUD)\n- **09. Notifications** (List, Unread Count, Mark Read, Mark All Read)`,
    schema: "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"
  },
  auth: {
    type: "bearer",
    bearer: [{ key: "token", value: "{{vendorToken}}", type: "string" }]
  },
  event: [
    {
      listen: "prerequest",
      script: {
        type: "text/javascript",
        exec: [
          "if (!pm.collectionVariables.get('baseUrl')) {",
          "    pm.collectionVariables.set('baseUrl', 'http://localhost:8080');",
          "}"
        ]
      }
    }
  ],
  variable: [
    { key: "baseUrl", value: "http://localhost:8080", type: "string" },
    { key: "vendorIdentifier", value: "vendor@example.com", type: "string" },
    { key: "vendorPassword", value: "Vendor@123", type: "string" },
    { key: "vendorToken", value: "", type: "string" },
    { key: "refreshToken", value: "", type: "string" },
    { key: "facilityId", value: "", type: "string" },
    { key: "childId", value: "", type: "string" },
    { key: "amenityId", value: "PARKING", type: "string" },
    { key: "bookingId", value: "", type: "string" },
    { key: "paymentId", value: "", type: "string" },
    { key: "refundId", value: "", type: "string" },
    { key: "quoteId", value: "", type: "string" },
    { key: "couponId", value: "", type: "string" },
    { key: "notificationId", value: "", type: "string" }
  ],
  item: []
};

function makeReq(options) {
  const {
    name,
    method,
    urlPath,
    queryParams = [],
    pathVariables = [],
    body = null,
    formdata = null,
    description = "",
    noAuth = false,
    testScript = ""
  } = options;

  const segs = urlPath.replace(/^\//, "").split("/");
  let rawUrl = "{{baseUrl}}/" + urlPath.replace(/^\//, "");
  const activeQuery = queryParams.filter(q => !q.disabled);
  if (activeQuery.length > 0) {
    rawUrl += "?" + activeQuery.map(q => `${q.key}=${encodeURIComponent(q.value)}`).join("&");
  }

  const urlObj = { raw: rawUrl, host: ["{{baseUrl}}"], path: segs };
  if (queryParams.length > 0) {
    urlObj.query = queryParams.map(q => {
      const entry = { key: q.key, value: q.value, description: q.description || "" };
      if (q.disabled) entry.disabled = true;
      return entry;
    });
  }
  if (pathVariables.length > 0) {
    urlObj.variable = pathVariables.map(v => ({ key: v.key, value: v.value, description: v.description || "" }));
  }

  const headers = body ? [{ key: "Content-Type", value: "application/json" }] : [];
  const reqItem = {
    name,
    request: { method, header: headers, url: urlObj, description },
    response: []
  };

  if (noAuth) reqItem.request.auth = { type: "noauth" };
  if (formdata) {
    reqItem.request.body = {
      mode: "formdata",
      formdata
    };
  } else if (body) {
    reqItem.request.body = {
      mode: "raw",
      raw: JSON.stringify(body, null, 2),
      options: { raw: { language: "json" } }
    };
  }

  const defaultTest = [
    "pm.test(\"Status code is 2xx\", function () {",
    "    pm.expect(pm.response.code).to.be.oneOf([200, 201, 204]);",
    "});",
    "if (pm.response.code !== 204 && pm.response.headers.get(\"Content-Type\") && pm.response.headers.get(\"Content-Type\").includes(\"application/json\")) {",
    "    const b = pm.response.json();",
    "    pm.test(\"Response has success flag\", function () {",
    "        pm.expect(b).to.have.property(\"success\");",
    "    });",
    "}"
  ];

  reqItem.event = [{
    listen: "test",
    script: { type: "text/javascript", exec: testScript ? [testScript, ...defaultTest] : defaultTest }
  }];
  return reqItem;
}

const captureTokensScript = [
  "if (pm.response.code === 200) {",
  "    const res = pm.response.json();",
  "    if (res && res.data && res.data.accessToken) {",
  "        pm.collectionVariables.set('vendorToken', res.data.accessToken);",
  "        if (res.data.refreshToken) pm.collectionVariables.set('refreshToken', res.data.refreshToken);",
  "    }",
  "}"
].join("\n");

const authFolder = {
  name: "00. Vendor Authentication & Account Recovery",
  item: [
    makeReq({
      name: "Register Vendor Account",
      method: "POST",
      urlPath: "api/v1/auth/register/vendor",
      noAuth: true,
      body: {
        fullName: "Rajesh Verma",
        email: "{{vendorIdentifier}}",
        phoneNumber: "+919876543210",
        password: "{{vendorPassword}}",
        address: "MG Road, Bengaluru"
      },
      description: "Registers a new vendor (ROLE_HALL_OWNER), initializes the vendors row, and sends verification OTP."
    }),
    makeReq({
      name: "Verify Email OTP",
      method: "POST",
      urlPath: "api/v1/auth/register/verify-email",
      noAuth: true,
      body: { target: "{{vendorIdentifier}}", otpCode: "123456" },
      description: "Verifies email OTP and stores accessToken + refreshToken.",
      testScript: captureTokensScript
    }),
    makeReq({
      name: "Verify Phone OTP",
      method: "POST",
      urlPath: "api/v1/auth/register/verify-phone",
      noAuth: true,
      body: { target: "+919876543210", otpCode: "123456" },
      description: "Verifies phone OTP and stores accessToken + refreshToken.",
      testScript: captureTokensScript
    }),
    makeReq({
      name: "Resend OTP",
      method: "POST",
      urlPath: "api/v1/auth/otp/resend",
      noAuth: true,
      body: { target: "{{vendorIdentifier}}", otpType: "EMAIL_VERIFICATION" },
      description: "Resends verification OTP (EMAIL_VERIFICATION or PHONE_VERIFICATION)."
    }),
    makeReq({
      name: "Vendor Login (Get & Store vendorToken)",
      method: "POST",
      urlPath: "api/v1/auth/login",
      noAuth: true,
      body: { identifier: "{{vendorIdentifier}}", password: "{{vendorPassword}}" },
      description: "Standard login using email or phone identifier; saves accessToken into `vendorToken`.",
      testScript: captureTokensScript
    }),
    makeReq({
      name: "Portal Login (RBAC Permissions & Vendor Summary)",
      method: "POST",
      urlPath: "api/v1/auth/portal/login",
      noAuth: true,
      body: { email: "{{vendorIdentifier}}", password: "{{vendorPassword}}" },
      description: "Unified portal login for Admin and Vendor accounts by email + password. Returns tokens, RBAC `permissions` keys, and `vendor` summary.",
      testScript: captureTokensScript
    }),
    makeReq({
      name: "Get Portal Access & Permissions",
      method: "GET",
      urlPath: "api/v1/auth/me/access",
      description: "Refreshes live RBAC permissions, vendor summary, and user profile for the authenticated portal session."
    }),
    makeReq({
      name: "Refresh Vendor Token",
      method: "POST",
      urlPath: "api/v1/auth/refresh",
      noAuth: true,
      body: { refreshToken: "{{refreshToken}}" },
      description: "Exchanges refreshToken for a new accessToken and refreshToken.",
      testScript: captureTokensScript
    }),
    makeReq({
      name: "Vendor Logout",
      method: "POST",
      urlPath: "api/v1/auth/logout",
      noAuth: true,
      body: { refreshToken: "{{refreshToken}}" },
      description: "Revokes the current refresh token."
    }),
    makeReq({
      name: "Logout From All Devices",
      method: "POST",
      urlPath: "api/v1/auth/logout/all-devices",
      description: "Revokes all active sessions for the authenticated user."
    }),
    makeReq({
      name: "Forgot Password",
      method: "POST",
      urlPath: "api/v1/auth/forgot-password",
      noAuth: true,
      body: { identifier: "{{vendorIdentifier}}" },
      description: "Sends a password reset link if the account exists."
    }),
    makeReq({
      name: "Reset Password",
      method: "POST",
      urlPath: "api/v1/auth/reset-password",
      noAuth: true,
      body: {
        identifier: "{{vendorIdentifier}}",
        token: "<reset_token>",
        newPassword: "NewVendor@123"
      },
      description: "Resets password using the reset token and revokes existing sessions."
    })
  ]
};

const vendorProfileFolder = {
  name: "01. Vendor Profile, KYC & Dashboard",
  item: [
    makeReq({
      name: "Get Vendor Dashboard",
      method: "GET",
      urlPath: "api/v1/vendors/dashboard",
      description: "Retrieves vendor dashboard summary (properties, bookings, net revenue, pendingQuotes, KYC/account status)."
    }),
    makeReq({
      name: "Get Vendor Profile",
      method: "GET",
      urlPath: "api/v1/vendors/me",
      description: "Retrieves the authenticated vendor's business profile, KYC status, masked bank details, and facility IDs."
    }),
    makeReq({
      name: "Update Vendor Business Profile",
      method: "PUT",
      urlPath: "api/v1/vendors/me",
      body: {
        businessName: "Royal Palace Banquets",
        businessAddress: "12 MG Road, Bengaluru",
        businessDescription: "Luxury wedding halls and boutique stays",
        businessType: "MARRIAGE_HALL",
        businessPhone: "+919876543210",
        businessEmail: "contact@royalpalace.in",
        website: "https://royalpalace.in",
        upiId: "royalpalace@okicici"
      },
      description: "Partial upsert of the vendor's business profile."
    }),
    makeReq({
      name: "Submit / Update Vendor KYC",
      method: "PUT",
      urlPath: "api/v1/vendors/me/kyc",
      body: {
        documentUrl: "https://example.com/kyc-document.pdf",
        gstNumber: "29ABCDE1234F1Z5",
        panNumber: "ABCDE1234F",
        businessName: "Verma Royal Venues Pvt Ltd",
        businessAddress: "12 MG Road, Bengaluru"
      },
      description: "Submits KYC document URL and tax IDs; sets kycStatus to SUBMITTED."
    }),
    makeReq({
      name: "Update Vendor Bank Account",
      method: "PUT",
      urlPath: "api/v1/vendors/me/bank-account",
      body: {
        accountNumber: "123456789012",
        ifsc: "ICIC0001234",
        holderName: "Rajesh Verma"
      },
      description: "Saves vendor payout bank account details (masked to last 4 digits)."
    }),
    makeReq({
      name: "List My Properties (Venues)",
      method: "GET",
      urlPath: "api/v1/vendors/me/properties",
      queryParams: [
        { key: "page", value: "0", description: "0-based page index" },
        { key: "size", value: "20", description: "Page size (1..100)" }
      ],
      description: "Lists all halls and hotels owned by the authenticated vendor.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    const items = res.data && (res.data.content || res.data.items || res.data);",
        "    if (Array.isArray(items) && items.length > 0 && items[0].id) {",
        "        pm.collectionVariables.set('facilityId', items[0].id);",
        "    }",
        "}"
      ].join("\n")
    })
  ]
};

const facilityFolder = {
  name: "02. Facilities — Marriage Halls & Hotels",
  item: [
    makeReq({
      name: "List My Facilities (Halls & Hotels)",
      method: "GET",
      urlPath: "api/v1/facilities/my-facilities",
      queryParams: [
        { key: "page", value: "0", description: "0-based page index" },
        { key: "size", value: "20", description: "Page size (1..100)" },
        { key: "type", value: "HALL", disabled: true, description: "Optional: HALL or HOTEL" },
        { key: "search", value: "", disabled: true, description: "Optional name/city filter" }
      ],
      description: "Lists all facilities owned by the vendor across all statuses (PENDING, APPROVED, BLOCKED, REJECTED).",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    const items = res.data && res.data.content;",
        "    if (Array.isArray(items) && items.length > 0 && items[0].id) {",
        "        pm.collectionVariables.set('facilityId', items[0].id);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Create Facility (Hall or Hotel)",
      method: "POST",
      urlPath: "api/v1/facilities",
      body: {
        name: "Grand Heritage Lawn",
        type: "HALL",
        description: "Spacious wedding lawn and AC banquet hall",
        city: "Bengaluru",
        state: "Karnataka",
        fullAddress: "45 Residency Road, Bengaluru",
        zipcode: "560025",
        country: "India",
        lat: 12.9716,
        lng: 77.5946,
        capacityPax: 500,
        seatingCapacity: 400,
        floatingCapacity: 650,
        basePricePerDay: 85000,
        amenityIds: ["PARKING", "AIR_CONDITIONING"],
        events: ["WEDDING", "RECEPTION"],
        images: [{ url: "https://example.com/hall-front.jpg", isCover: true }]
      },
      description: "Creates a new HALL or HOTEL listing (supports application/json or multipart/form-data; at least 1 image required).",
      testScript: [
        "if (pm.response.code === 200 || pm.response.code === 201) {",
        "    const res = pm.response.json();",
        "    if (res.data && res.data.id) pm.collectionVariables.set('facilityId', res.data.id);",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Get Facility Detail",
      method: "GET",
      urlPath: "api/v1/facilities/:id",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      description: "Fetches full facility details (works for owner's PENDING/BLOCKED/REJECTED listings too)."
    }),
    makeReq({
      name: "Update Facility / Hall",
      method: "PUT",
      urlPath: "api/v1/facilities/:id",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      body: {
        name: "Grand Heritage Lawn Updated",
        description: "Updated description with bridal suite",
        basePricePerDay: 90000
      },
      description: "Updates an owned facility (alias: PUT /api/v1/halls/:id)."
    }),
    makeReq({
      name: "Delete Facility (Hall or Hotel)",
      method: "DELETE",
      urlPath: "api/v1/facilities/:id",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      description: "Soft-deletes an owned hall or hotel listing."
    }),
    makeReq({
      name: "Block My Facility",
      method: "POST",
      urlPath: "api/v1/facilities/:id/block",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      body: { action: "BLOCK" },
      description: "Blocks an owned APPROVED facility (UNBLOCK is admin-only)."
    })
  ]
};

const policiesEventsFolder = {
  name: "03. Policies, Cancellation, Events, Amenities & FAQs",
  item: [
    makeReq({
      name: "List Facility Policies",
      method: "GET",
      urlPath: "api/v1/facilities/:id/policies",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      noAuth: true,
      description: "Lists custom rules and policies for a facility."
    }),
    makeReq({
      name: "Create Facility Policy",
      method: "POST",
      urlPath: "api/v1/facilities/:id/policies",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      body: { policyType: "NOISE_CURFEW", description: "Outdoor DJ music must stop by 10:00 PM." },
      description: "Adds a policy item to an owned facility.",
      testScript: [
        "if (pm.response.code === 200 || pm.response.code === 201) {",
        "    const res = pm.response.json();",
        "    if (res.data && res.data.id) pm.collectionVariables.set('childId', res.data.id);",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Update Facility Policy",
      method: "PUT",
      urlPath: "api/v1/facilities/:id/policies/:childId",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" },
        { key: "childId", value: "{{childId}}", description: "Policy UUID" }
      ],
      body: { policyType: "NOISE_CURFEW", description: "Outdoor music ends at 10:30 PM." },
      description: "Updates an existing facility policy item."
    }),
    makeReq({
      name: "Delete Facility Policy",
      method: "DELETE",
      urlPath: "api/v1/facilities/:id/policies/:childId",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" },
        { key: "childId", value: "{{childId}}", description: "Policy UUID" }
      ],
      description: "Deletes a facility policy item."
    }),
    makeReq({
      name: "List Facility Cancellation Policies",
      method: "GET",
      urlPath: "api/v1/facilities/:id/cancellation-policies",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      noAuth: true,
      description: "Lists cancellation tiers for a facility."
    }),
    makeReq({
      name: "Create / Update Cancellation Policy",
      method: "POST",
      urlPath: "api/v1/facilities/:id/cancellation-policies",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      body: { policyType: "MODERATE", daysBeforeEvent: 15, refundPercentage: 50 },
      description: "Upserts a cancellation tier for an owned facility."
    }),
    makeReq({
      name: "Delete Cancellation Policy",
      method: "DELETE",
      urlPath: "api/v1/facilities/:id/cancellation-policies/:childId",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" },
        { key: "childId", value: "{{childId}}", description: "Cancellation policy UUID" }
      ],
      description: "Removes a cancellation tier from an owned facility."
    }),
    makeReq({
      name: "List Event Types Catalogue",
      method: "GET",
      urlPath: "api/v1/events",
      noAuth: true,
      description: "Lists all supported event types in the catalogue."
    }),
    makeReq({
      name: "Get Facility Supported Events",
      method: "GET",
      urlPath: "api/v1/facilities/:id/events",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      noAuth: true,
      description: "Lists event types supported by the facility."
    }),
    makeReq({
      name: "Set Facility Supported Events",
      method: "PUT",
      urlPath: "api/v1/facilities/:id/events",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      body: { events: ["WEDDING", "RECEPTION", "SANGEET"] },
      description: "Replaces the supported event types for an owned facility."
    }),
    makeReq({
      name: "List Available Amenities",
      method: "GET",
      urlPath: "api/v1/amenities",
      noAuth: true,
      description: "Lists available platform amenities (id, name, code, applicableType)."
    }),
    makeReq({
      name: "Attach Amenity to Facility",
      method: "POST",
      urlPath: "api/v1/facilities/:id/amenities/:amenityId",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" },
        { key: "amenityId", value: "{{amenityId}}", description: "Amenity UUID or code (e.g. PARKING)" }
      ],
      description: "Attaches an amenity (by UUID or code) to an owned facility."
    }),
    makeReq({
      name: "Remove Amenity from Facility",
      method: "DELETE",
      urlPath: "api/v1/facilities/:id/amenities/:amenityId",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" },
        { key: "amenityId", value: "{{amenityId}}", description: "Amenity UUID" }
      ],
      description: "Detaches an amenity (UUID required) from an owned facility."
    }),
    makeReq({
      name: "List Facility FAQs",
      method: "GET",
      urlPath: "api/v1/facilities/:id/faqs",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      noAuth: true,
      description: "Lists FAQs for a facility."
    }),
    makeReq({
      name: "Add Facility FAQ",
      method: "POST",
      urlPath: "api/v1/facilities/:id/faqs",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      body: { question: "Is outside catering allowed?", answer: "Yes, with prior approval.", sortOrder: 1 },
      description: "Adds an FAQ to an owned facility."
    }),
    makeReq({
      name: "Update Facility FAQ",
      method: "PUT",
      urlPath: "api/v1/facilities/:id/faqs/:childId",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" },
        { key: "childId", value: "{{childId}}", description: "FAQ UUID" }
      ],
      body: { answer: "Yes, outside vegetarian catering is permitted.", sortOrder: 1 },
      description: "Partially updates an FAQ on an owned facility."
    }),
    makeReq({
      name: "Delete Facility FAQ",
      method: "DELETE",
      urlPath: "api/v1/facilities/:id/faqs/:childId",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" },
        { key: "childId", value: "{{childId}}", description: "FAQ UUID" }
      ],
      description: "Deletes an FAQ from an owned facility."
    })
  ]
};

const mediaFolder = {
  name: "04. Facility Media — Images & Videos",
  item: [
    makeReq({
      name: "Upload Facility Media (Images & Videos — Multipart)",
      method: "POST",
      urlPath: "api/v1/facilities/:id/media",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      formdata: [
        { key: "media", type: "file", src: [], description: "Image (JPEG/PNG/WebP/GIF <= 10MB) or Video (MP4/MOV <= 200MB)" },
        { key: "isCover", value: "true", type: "text", description: "Mark first image as cover" }
      ],
      description: "Uploads mixed images and/or videos via multipart/form-data (max 25 files, 250 MB total)."
    }),
    makeReq({
      name: "Reorder Facility Media (Images & Videos)",
      method: "PUT",
      urlPath: "api/v1/facilities/:id/media/reorder",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      body: { order: ["{{childId}}"] },
      description: "Atomically updates sort_order across images and videos."
    }),
    makeReq({
      name: "Set Cover Image",
      method: "PUT",
      urlPath: "api/v1/facilities/:id/images/:childId/cover",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" },
        { key: "childId", value: "{{childId}}", description: "Image UUID" }
      ],
      description: "Marks an image as the sole cover image for the facility."
    }),
    makeReq({
      name: "Delete Facility Media",
      method: "DELETE",
      urlPath: "api/v1/facilities/:id/media/:childId",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" },
        { key: "childId", value: "{{childId}}", description: "Media UUID (image or video)" }
      ],
      description: "Deletes an image or video belonging to the facility."
    })
  ]
};

const paymentPolicyFolder = {
  name: "05. Facility Payment Policy",
  item: [
    makeReq({
      name: "Get Facility Payment Policy",
      method: "GET",
      urlPath: "api/v1/facilities/:facilityId/payment-policy",
      pathVariables: [{ key: "facilityId", value: "{{facilityId}}", description: "Facility UUID" }],
      description: "Reads payment & cancellation policy override for a facility (or marketplace fallback)."
    }),
    makeReq({
      name: "Update Facility Payment Policy",
      method: "PUT",
      urlPath: "api/v1/facilities/:facilityId/payment-policy",
      pathVariables: [{ key: "facilityId", value: "{{facilityId}}", description: "Facility UUID" }],
      body: {
        advancePercent: 30,
        minAdvanceAmount: 5000,
        maxAdvanceAmount: 100000,
        balanceDueHoursBeforeEvent: 48,
        cancellationWindowHours: 72,
        cancellationPenaltyPercent: 20
      },
      description: "Sets or updates payment policy override for an owned facility."
    })
  ]
};

const bookingFolder = {
  name: "06. Owner Bookings & Refunds",
  item: [
    makeReq({
      name: "List Owner Bookings",
      method: "GET",
      urlPath: "api/v1/bookings/owner",
      queryParams: [
        { key: "page", value: "0", description: "0-based page index" },
        { key: "size", value: "20", description: "Page size (1..100)" },
        { key: "status", value: "", disabled: true, description: "PENDING, CONFIRMED, REJECTED, CANCELLED, COMPLETED, EXPIRED" },
        { key: "referenceId", value: "", disabled: true, description: "Optional booking reference ID" }
      ],
      description: "Lists bookings across all venues owned by the vendor.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    const items = res.data && (res.data.content || res.data.items || res.data);",
        "    if (Array.isArray(items) && items.length > 0 && items[0].id) {",
        "        pm.collectionVariables.set('bookingId', items[0].id);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Get Booking Detail",
      method: "GET",
      urlPath: "api/v1/bookings/:id",
      pathVariables: [{ key: "id", value: "{{bookingId}}", description: "Booking UUID or Reference ID" }],
      description: "Gets full booking details by UUID or Reference ID."
    }),
    makeReq({
      name: "Update Booking Status (Unified)",
      method: "POST",
      urlPath: "api/v1/bookings/:id/status",
      pathVariables: [{ key: "id", value: "{{bookingId}}", description: "Booking UUID" }],
      body: { type: "confirm", reason: "Confirmed by owner" },
      description: "Confirms or rejects a booking (type: 'confirm' | 'reject'; supports POST, PUT, PATCH)."
    }),
    makeReq({
      name: "Acknowledge Booking Notification",
      method: "POST",
      urlPath: "api/v1/bookings/:id/acknowledge",
      pathVariables: [{ key: "id", value: "{{bookingId}}", description: "Booking UUID" }],
      description: "Marks a booking notification as acknowledged so reminder chases stop."
    }),
    makeReq({
      name: "Initiate Payment Refund",
      method: "POST",
      urlPath: "api/v1/refunds/:paymentId",
      pathVariables: [{ key: "paymentId", value: "{{paymentId}}", description: "Payment UUID" }],
      queryParams: [
        { key: "amount", value: "5000", description: "Positive refund amount" },
        { key: "reason", value: "Booking cancelled by customer", description: "Optional reason (max 255 chars)" }
      ],
      description: "Initiates a partial or full refund for a booking payment."
    }),
    makeReq({
      name: "Sync Refund Status",
      method: "POST",
      urlPath: "api/v1/refunds/:refundId/sync",
      pathVariables: [{ key: "refundId", value: "{{refundId}}", description: "Refund UUID" }],
      description: "Synchronizes refund status with the payment gateway."
    })
  ]
};

const quoteFolder = {
  name: "07. Owner Quotes & Negotiations",
  item: [
    makeReq({
      name: "List Owner Quotes",
      method: "GET",
      urlPath: "api/v1/quotes/owner",
      queryParams: [
        { key: "page", value: "0", description: "0-based page index" },
        { key: "size", value: "20", description: "Page size (1..100)" },
        { key: "status", value: "", disabled: true, description: "Optional status filter" }
      ],
      description: "Lists custom quote requests received for owned venues.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    const items = res.data && (res.data.content || res.data.items || res.data);",
        "    if (Array.isArray(items) && items.length > 0 && items[0].id) {",
        "        pm.collectionVariables.set('quoteId', items[0].id);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Get Owner Quote Stats",
      method: "GET",
      urlPath: "api/v1/quotes/owner/stats",
      description: "Returns quote summary statistics for the vendor."
    }),
    makeReq({
      name: "Get Quote Detail",
      method: "GET",
      urlPath: "api/v1/quotes/:id",
      pathVariables: [{ key: "id", value: "{{quoteId}}", description: "Quote UUID" }],
      description: "Fetches full quote details including versions, messages, and attachments."
    }),
    makeReq({
      name: "Reply to Quote (Owner Offer)",
      method: "POST",
      urlPath: "api/v1/quotes/:id/reply",
      pathVariables: [{ key: "id", value: "{{quoteId}}", description: "Quote UUID" }],
      body: {
        items: [
          { name: "Main Banquet Hall Rental", quantity: 1, unitPrice: 150000 },
          { name: "Stage Floral Decoration", quantity: 1, unitPrice: 25000 }
        ],
        discount: 10000,
        tax: 29700,
        serviceCharge: 5000,
        notes: "Includes valet parking and basic lighting.",
        validUntil: "2027-01-15"
      },
      description: "Creates an immutable quote version as the venue owner and sets status to REPLIED."
    }),
    makeReq({
      name: "Accept Customer Counter-Offer",
      method: "POST",
      urlPath: "api/v1/quotes/:id/accept",
      pathVariables: [{ key: "id", value: "{{quoteId}}", description: "Quote UUID" }],
      description: "Accepts a customer's COUNTERED offer."
    }),
    makeReq({
      name: "Reject Quote",
      method: "POST",
      urlPath: "api/v1/quotes/:id/reject",
      pathVariables: [{ key: "id", value: "{{quoteId}}", description: "Quote UUID" }],
      body: { reason: "Requested dates no longer available" },
      description: "Rejects an open quote request."
    }),
    makeReq({
      name: "List Quote Messages",
      method: "GET",
      urlPath: "api/v1/quotes/:id/messages",
      pathVariables: [{ key: "id", value: "{{quoteId}}", description: "Quote UUID" }],
      description: "Lists negotiation chat messages on a quote."
    }),
    makeReq({
      name: "Send Quote Message",
      method: "POST",
      urlPath: "api/v1/quotes/:id/messages",
      pathVariables: [{ key: "id", value: "{{quoteId}}", description: "Quote UUID" }],
      body: { content: "We can include extra 2 hours for setup.", messageType: "TEXT" },
      description: "Posts a message in the quote negotiation thread."
    }),
    makeReq({
      name: "List Quote Attachments",
      method: "GET",
      urlPath: "api/v1/quotes/:id/attachments",
      pathVariables: [{ key: "id", value: "{{quoteId}}", description: "Quote UUID" }],
      description: "Lists attachments linked to a quote."
    }),
    makeReq({
      name: "Add Quote Attachment",
      method: "POST",
      urlPath: "api/v1/quotes/:id/attachments",
      pathVariables: [{ key: "id", value: "{{quoteId}}", description: "Quote UUID" }],
      body: {
        fileName: "catering-menu.pdf",
        fileUrl: "https://example.com/catering-menu.pdf",
        contentType: "application/pdf",
        sizeBytes: 245760
      },
      description: "Links an uploaded attachment URL to a quote."
    })
  ]
};

const couponFolder = {
  name: "08. Vendor Coupons",
  item: [
    makeReq({
      name: "List My Coupons",
      method: "GET",
      urlPath: "api/v1/coupons",
      description: "Lists coupons created by the authenticated vendor.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    const items = res.data;",
        "    if (Array.isArray(items) && items.length > 0 && items[0].id) {",
        "        pm.collectionVariables.set('couponId', items[0].id);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Create Vendor Coupon",
      method: "POST",
      urlPath: "api/v1/coupons",
      body: {
        code: "ROYAL10",
        description: "10% off up to INR 15,000 on hall bookings",
        facilityId: "{{facilityId}}",
        discountType: "PERCENT",
        discountValue: 10,
        maxDiscount: 15000,
        minBookingAmount: 50000,
        validFrom: "2026-12-20",
        validUntil: "2027-03-31",
        usageLimit: 50,
        isActive: true,
        bannerImage: "https://example.com/coupon-banner.png"
      },
      description: "Creates a vendor-owned coupon strictly scoped to an owned facilityId (discountType: PERCENT or FLAT).",
      testScript: [
        "if (pm.response.code === 200 || pm.response.code === 201) {",
        "    const res = pm.response.json();",
        "    if (res.data && res.data.id) pm.collectionVariables.set('couponId', res.data.id);",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Update Vendor Coupon",
      method: "PUT",
      urlPath: "api/v1/coupons/:id",
      pathVariables: [{ key: "id", value: "{{couponId}}", description: "Coupon UUID" }],
      body: {
        code: "ROYAL10",
        description: "Updated 12% off on hall bookings",
        facilityId: "{{facilityId}}",
        discountType: "PERCENT",
        discountValue: 12,
        maxDiscount: 20000,
        minBookingAmount: 50000,
        validFrom: "2026-12-20",
        validUntil: "2027-06-30",
        usageLimit: 100,
        isActive: true
      },
      description: "Updates an owned coupon."
    }),
    makeReq({
      name: "Delete Vendor Coupon",
      method: "DELETE",
      urlPath: "api/v1/coupons/:id",
      pathVariables: [{ key: "id", value: "{{couponId}}", description: "Coupon UUID" }],
      description: "Soft-deletes an owned coupon."
    })
  ]
};

const notificationFolder = {
  name: "09. Notifications",
  item: [
    makeReq({
      name: "List My Notifications",
      method: "GET",
      urlPath: "api/v1/notifications",
      queryParams: [
        { key: "limit", value: "20", description: "Page size (1..100)" },
        { key: "unreadOnly", value: "false", description: "Filter unread only" },
        { key: "before", value: "", disabled: true, description: "Keyset cursor from nextBefore" }
      ],
      description: "Lists the authenticated user's notification feed.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    if (res.data && Array.isArray(res.data.content) && res.data.content.length > 0) {",
        "        pm.collectionVariables.set('notificationId', res.data.content[0].id);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Get Unread Notification Count",
      method: "GET",
      urlPath: "api/v1/notifications/unread-count",
      description: "Returns unread notification count for the bell badge."
    }),
    makeReq({
      name: "Mark Notification as Read",
      method: "PUT",
      urlPath: "api/v1/notifications/:id/read",
      pathVariables: [{ key: "id", value: "{{notificationId}}", description: "Notification UUID" }],
      description: "Marks a single notification as read (also supports PATCH)."
    }),
    makeReq({
      name: "Mark All Notifications as Read",
      method: "PUT",
      urlPath: "api/v1/notifications/read-all",
      description: "Marks all notifications as read (also supports PATCH)."
    })
  ]
};

collection.item = [
  authFolder,
  vendorProfileFolder,
  facilityFolder,
  policiesEventsFolder,
  mediaFolder,
  paymentPolicyFolder,
  bookingFolder,
  quoteFolder,
  couponFolder,
  notificationFolder
];

const totalRequests = collection.item.reduce((acc, f) => acc + f.item.length, 0);
console.log(`Generated vendor collection with ${collection.item.length} folders and ${totalRequests} endpoints.`);

const outVenue = path.join(WORKSPACE_ROOT, "vendor_postman_collection.json");
const outWed = path.join(ROOT, "vendor_postman_collection.json");
const jsonStr = JSON.stringify(collection, null, 2);

fs.writeFileSync(outVenue, jsonStr, "utf8");
fs.writeFileSync(outWed, jsonStr, "utf8");
console.log("Successfully wrote:");
console.log(" - " + outVenue);
console.log(" - " + outWed);
