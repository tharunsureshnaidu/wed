const fs = require("fs");
const path = require("path");

const ROOT = path.resolve(__dirname, "..");
const WED_ROOT = path.resolve(ROOT, "..");
const WORKSPACE_ROOT = path.resolve(WED_ROOT, "..");

const collection = {
  info: {
    name: "ApnaVenue — Vendor / Owner APIs Collection",
    description: `# ApnaVenue / Marriage Hall Booking — Vendor & Hall Owner APIs Collection\n\nPostman collection for all **Vendor / Hall Owner** (\`ROLE_HALL_OWNER\`) APIs verified against the Go backend.\n\n### 🔐 Authentication:\n- All protected endpoints use \`{{vendorToken}}\` (Bearer JWT).\n- Run **00. Vendor Authentication -> Vendor Login** to capture \`{{vendorToken}}\` automatically.\n\n### 📦 Coverage:\n- **00. Vendor Authentication** (Register, Login, Refresh, Logout)\n- **01. Vendor Profile, KYC & Dashboard** (Dashboard, Profile, KYC, Bank Account, Properties)\n- **02. Facilities, Halls & Hotels** (Create, Read, Update, Delete, Block)\n- **03. Inventory, Addons, Policies & Events** (Hourly Packages, Room Types, Addons, Advance Rules, Policies, Cancellation Policies, Events)\n- **04. Amenities, FAQs & Media** (Amenities, FAQs, Images)\n- **05. Owner Bookings & Refunds** (List, Detail, Confirm, Reject, Status, Acknowledge, Refund)\n- **06. Owner Quotes & Negotiations** (List, Stats, Detail, Reply, Counter, Accept, Reject, Messages, Attachments)\n- **07. Vendor Coupons** (Vendor-scoped Coupon CRUD)\n- **08. Facility Payment Policy** (Get & Update Venue Payment Policy)`,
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
    { key: "amenityId", value: "1", type: "string" },
    { key: "bookingId", value: "", type: "string" },
    { key: "paymentId", value: "", type: "string" },
    { key: "quoteId", value: "", type: "string" },
    { key: "couponId", value: "", type: "string" }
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
    description = "",
    noAuth = false,
    testScript = ""
  } = options;

  const segs = urlPath.replace(/^\//, "").split("/");
  let rawUrl = "{{baseUrl}}/" + urlPath.replace(/^\//, "");
  if (queryParams.length > 0) {
    rawUrl += "?" + queryParams.map(q => `${q.key}=${encodeURIComponent(q.value)}`).join("&");
  }

  const urlObj = { raw: rawUrl, host: ["{{baseUrl}}"], path: segs };
  if (queryParams.length > 0) {
    urlObj.query = queryParams.map(q => ({ key: q.key, value: q.value, description: q.description || "" }));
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
  if (body) {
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

const authFolder = {
  name: "00. Vendor Authentication",
  item: [
    makeReq({
      name: "Register Vendor Account",
      method: "POST",
      urlPath: "api/v1/auth/register/vendor",
      noAuth: true,
      body: {
        fullName: "Rajesh Verma",
        email: "vendor@example.com",
        phoneNumber: "+919876543210",
        password: "Vendor@123",
        businessName: "Royal Heritage Banquets",
        businessAddress: "MG Road, Bengaluru"
      },
      description: "Registers a new vendor (ROLE_HALL_OWNER) account."
    }),
    makeReq({
      name: "Vendor Login (Get & Store vendorToken)",
      method: "POST",
      urlPath: "api/v1/auth/login",
      noAuth: true,
      body: { identifier: "{{vendorIdentifier}}", password: "{{vendorPassword}}" },
      description: "Logs in as a vendor and saves accessToken into `vendorToken`.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    if (res && res.data && res.data.accessToken) {",
        "        pm.collectionVariables.set('vendorToken', res.data.accessToken);",
        "        if (res.data.refreshToken) pm.collectionVariables.set('refreshToken', res.data.refreshToken);",
        "    }",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Refresh Vendor Token",
      method: "POST",
      urlPath: "api/v1/auth/refresh",
      noAuth: true,
      body: { refreshToken: "{{refreshToken}}" },
      description: "Exchanges refreshToken for a new accessToken."
    }),
    makeReq({
      name: "Vendor Logout",
      method: "POST",
      urlPath: "api/v1/auth/logout",
      body: { refreshToken: "{{refreshToken}}" },
      description: "Revokes the current refresh token."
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
      description: "Retrieves vendor dashboard summary (properties, bookings, revenue)."
    }),
    makeReq({
      name: "Get Vendor Profile",
      method: "GET",
      urlPath: "api/v1/vendors/me",
      description: "Retrieves the authenticated vendor's business profile, KYC status, and bank status."
    }),
    makeReq({
      name: "Update Vendor Business Profile",
      method: "PUT",
      urlPath: "api/v1/vendors/me",
      body: {
        businessName: "Royal Heritage Banquets & Hotels",
        businessAddress: "12 MG Road, Bengaluru, Karnataka",
        businessDescription: "Premium wedding halls and boutique stays",
        businessType: "MARRIAGE_HALL",
        businessPhone: "+919876543210",
        businessEmail: "contact@royalheritage.example.com",
        website: "https://royalheritage.example.com"
      },
      description: "Creates or updates the vendor's business profile."
    }),
    makeReq({
      name: "Submit / Update Vendor KYC",
      method: "PUT",
      urlPath: "api/v1/vendors/me/kyc",
      body: {
        businessName: "Royal Heritage Banquets",
        businessAddress: "12 MG Road, Bengaluru",
        gstNumber: "29ABCDE1234F1Z5",
        panNumber: "ABCDE1234F",
        kycDocumentUrl: "https://example.com/kyc.pdf"
      },
      description: "Submits or updates vendor KYC details for admin verification."
    }),
    makeReq({
      name: "Update Vendor Bank Account",
      method: "PUT",
      urlPath: "api/v1/vendors/me/bank-account",
      body: {
        bankHolderName: "Royal Heritage Banquets",
        bankAccountNumber: "123456789012",
        bankIfsc: "HDFC0001234",
        upiId: "royalheritage@hdfcbank"
      },
      description: "Updates vendor payout bank account and UPI details."
    }),
    makeReq({
      name: "List My Properties (Venues)",
      method: "GET",
      urlPath: "api/v1/vendors/me/properties",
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
  name: "02. Facilities, Halls & Hotels",
  item: [
    makeReq({
      name: "Create Facility (Generic)",
      method: "POST",
      urlPath: "api/v1/facilities",
      body: {
        name: "Grand Sapphire Banquet",
        type: "HALL",
        description: "Spacious air-conditioned wedding hall",
        city: "Bengaluru",
        state: "Karnataka",
        fullAddress: "45 Residency Road, Bengaluru",
        zipcode: "560025",
        capacity: 500,
        basePricePerDay: 85000
      },
      description: "Creates a new hall or hotel listing.",
      testScript: [
        "if (pm.response.code === 200 || pm.response.code === 201) {",
        "    const res = pm.response.json();",
        "    if (res.data && res.data.id) pm.collectionVariables.set('facilityId', res.data.id);",
        "}"
      ].join("\n")
    }),
    makeReq({
      name: "Create Marriage Hall",
      method: "POST",
      urlPath: "api/v1/halls",
      body: {
        name: "Emerald Lawn & Hall",
        description: "Outdoor lawn and indoor banquet",
        city: "Bengaluru",
        state: "Karnataka",
        fullAddress: "88 Indiranagar, Bengaluru",
        zipcode: "560038",
        capacity: 600,
        basePricePerDay: 110000
      },
      description: "Creates a new marriage hall listing."
    }),
    makeReq({
      name: "Create Hotel",
      method: "POST",
      urlPath: "api/v1/hotels",
      body: {
        name: "Crown Plaza Residency",
        description: "Boutique hotel with hourly and daily stays",
        city: "Bengaluru",
        state: "Karnataka",
        fullAddress: "14 Koramangala, Bengaluru",
        zipcode: "560034",
        basePricePerDay: 4500
      },
      description: "Creates a new hotel listing."
    }),
    makeReq({
      name: "Get Facility Detail",
      method: "GET",
      urlPath: "api/v1/facilities/:id",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      description: "Fetches full facility details (works for owner's PENDING/BLOCKED listings too)."
    }),
    makeReq({
      name: "Update Hotel",
      method: "PUT",
      urlPath: "api/v1/hotels/:id",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Hotel UUID" }],
      body: {
        name: "Crown Plaza Residency Updated",
        description: "Updated boutique hotel description",
        basePricePerDay: 5000
      },
      description: "Updates an owned hotel listing."
    }),
    makeReq({
      name: "Delete Hall",
      method: "DELETE",
      urlPath: "api/v1/halls/:id",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Hall UUID" }],
      description: "Soft-deletes an owned hall listing."
    }),
    makeReq({
      name: "Block / Unblock My Facility",
      method: "POST",
      urlPath: "api/v1/facilities/:id/block",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      body: { action: "BLOCK" },
      description: "Blocks or unblocks an owned facility. Pass `{\"action\": \"BLOCK\"}` or `{\"action\": \"UNBLOCK\"}`, or send an empty body to toggle between BLOCKED and APPROVED."
    })
  ]
};

const inventoryFolder = {
  name: "03. Inventory, Addons, Policies & Events",
  item: [
    makeReq({
      name: "List Hotel Hourly Packages",
      method: "GET",
      urlPath: "api/v1/hotels/:id/hourly-packages",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Hotel UUID" }],
      description: "Lists hourly stay packages configured for a hotel."
    }),
    makeReq({
      name: "Create Hotel Hourly Package",
      method: "POST",
      urlPath: "api/v1/hotels/:id/hourly-packages",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Hotel UUID" }],
      body: { hours: 4, price: 2500 },
      description: "Adds an hourly stay package to an owned hotel (hours 1-24, max 3 options per hotel)."
    }),
    makeReq({
      name: "Delete Hotel Hourly Package",
      method: "DELETE",
      urlPath: "api/v1/hotels/:id/hourly-packages/:childId",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Hotel UUID" },
        { key: "childId", value: "{{childId}}", description: "Hourly package UUID" }
      ],
      description: "Removes an hourly package from an owned hotel."
    }),
    makeReq({
      name: "Delete Hotel Room Type",
      method: "DELETE",
      urlPath: "api/v1/hotels/:id/room-types/:childId",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Hotel UUID" },
        { key: "childId", value: "{{childId}}", description: "Room type UUID" }
      ],
      description: "Removes a room type from an owned hotel."
    }),
    makeReq({
      name: "Create Hall Addon",
      method: "POST",
      urlPath: "api/v1/halls/:id/addons",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Hall UUID" }],
      body: { name: "DJ & Sound System", price: 15000, description: "Full stage lighting and DJ" },
      description: "Adds a paid addon service to an owned hall."
    }),
    makeReq({
      name: "Delete Hall Addon",
      method: "DELETE",
      urlPath: "api/v1/halls/:id/addons/:childId",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Hall UUID" },
        { key: "childId", value: "{{childId}}", description: "Addon UUID" }
      ],
      description: "Deletes an addon from an owned hall."
    }),
    makeReq({
      name: "Set Hall Advance Rule",
      method: "POST",
      urlPath: "api/v1/halls/:id/advance-rules",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Hall UUID" }],
      body: { advancePercent: 30, minAdvanceAmount: 10000 },
      description: "Configures advance booking rule for an owned hall."
    }),
    makeReq({
      name: "List Facility Policies",
      method: "GET",
      urlPath: "api/v1/facilities/:id/policies",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      description: "Lists custom rules and policies for a facility."
    }),
    makeReq({
      name: "Create Facility Policy",
      method: "POST",
      urlPath: "api/v1/facilities/:id/policies",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      body: { title: "Music Curfew", description: "Outdoor music allowed until 10:00 PM." },
      description: "Adds a policy item to an owned facility."
    }),
    makeReq({
      name: "Update Facility Policy",
      method: "PUT",
      urlPath: "api/v1/facilities/:id/policies/:childId",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" },
        { key: "childId", value: "{{childId}}", description: "Policy UUID" }
      ],
      body: { title: "Music Curfew Updated", description: "Outdoor music allowed until 10:30 PM." },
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
      description: "Lists cancellation tiers for a facility."
    }),
    makeReq({
      name: "Create Facility Cancellation Policy",
      method: "POST",
      urlPath: "api/v1/facilities/:id/cancellation-policies",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      body: { hoursBeforeEvent: 168, refundPercent: 75 },
      description: "Creates a cancellation tier for an owned facility."
    }),
    makeReq({
      name: "Delete Facility Cancellation Policy",
      method: "DELETE",
      urlPath: "api/v1/facilities/:id/cancellation-policies/:childId",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" },
        { key: "childId", value: "{{childId}}", description: "Cancellation policy UUID" }
      ],
      description: "Removes a cancellation tier from an owned facility."
    }),
    makeReq({
      name: "Set Supported Events",
      method: "PUT",
      urlPath: "api/v1/facilities/:id/events",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      body: { eventTypes: ["WEDDING", "RECEPTION", "ENGAGEMENT"] },
      description: "Sets supported event types for an owned facility."
    })
  ]
};

const mediaFaqFolder = {
  name: "04. Amenities, FAQs & Media",
  item: [
    makeReq({
      name: "Attach Amenity to Facility",
      method: "POST",
      urlPath: "api/v1/facilities/:id/amenities/:amenityId",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" },
        { key: "amenityId", value: "{{amenityId}}", description: "Amenity ID" }
      ],
      description: "Attaches an amenity to an owned facility."
    }),
    makeReq({
      name: "Remove Amenity from Facility",
      method: "DELETE",
      urlPath: "api/v1/facilities/:id/amenities/:amenityId",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" },
        { key: "amenityId", value: "{{amenityId}}", description: "Amenity ID" }
      ],
      description: "Detaches an amenity from an owned facility."
    }),
    makeReq({
      name: "List Facility FAQs",
      method: "GET",
      urlPath: "api/v1/facilities/:id/faqs",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      description: "Lists FAQs for a facility."
    }),
    makeReq({
      name: "Add Facility FAQ",
      method: "POST",
      urlPath: "api/v1/facilities/:id/faqs",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      body: { question: "Is outside catering allowed?", answer: "Yes, with a nominal kitchen fee." },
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
      body: { question: "Is outside catering allowed?", answer: "Yes, outside caterers are welcome." },
      description: "Updates an FAQ on an owned facility."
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
    }),
    makeReq({
      name: "Add Facility Image",
      method: "POST",
      urlPath: "api/v1/facilities/:id/images",
      pathVariables: [{ key: "id", value: "{{facilityId}}", description: "Facility UUID" }],
      body: { url: "https://example.com/hall-front.jpg", isCover: true },
      description: "Adds an image URL (or multipart file upload) to an owned facility."
    }),
    makeReq({
      name: "Delete Facility Media",
      method: "DELETE",
      urlPath: "api/v1/facilities/:id/media/:childId",
      pathVariables: [
        { key: "id", value: "{{facilityId}}", description: "Facility UUID" },
        { key: "childId", value: "{{childId}}", description: "Media UUID (image or video)" }
      ],
      description: "Deletes an image or video from an owned facility."
    })
  ]
};

const bookingFolder = {
  name: "05. Owner Bookings & Refunds",
  item: [
    makeReq({
      name: "List Owner Bookings",
      method: "GET",
      urlPath: "api/v1/bookings/owner",
      queryParams: [
        { key: "status", value: "", description: "Optional status filter" },
        { key: "page", value: "0", description: "Page number" },
        { key: "size", value: "20", description: "Page size" }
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
      pathVariables: [{ key: "id", value: "{{bookingId}}", description: "Booking UUID" }],
      description: "Gets full booking details."
    }),
    makeReq({
      name: "Confirm Booking",
      method: "POST",
      urlPath: "api/v1/bookings/:id/confirm",
      pathVariables: [{ key: "id", value: "{{bookingId}}", description: "Booking UUID" }],
      body: { type: "confirm", reason: "Confirmed by venue owner" },
      description: "Confirms a pending booking."
    }),
    makeReq({
      name: "Reject Booking",
      method: "POST",
      urlPath: "api/v1/bookings/:id/reject",
      pathVariables: [{ key: "id", value: "{{bookingId}}", description: "Booking UUID" }],
      body: { reason: "Slot unavailable" },
      description: "Rejects a booking."
    }),
    makeReq({
      name: "Update Booking Status",
      method: "POST",
      urlPath: "api/v1/bookings/:id/status",
      pathVariables: [{ key: "id", value: "{{bookingId}}", description: "Booking UUID" }],
      body: { type: "confirm", reason: "Confirmed" },
      description: "Transitions booking status (supports POST, PUT, PATCH)."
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
      pathVariables: [{ key: "paymentId", value: "{{paymentId}}", description: "Payment ID" }],
      body: { amount: 5000, reason: "Owner-initiated refund" },
      description: "Initiates a partial or full refund for a booking payment."
    })
  ]
};

const quoteFolder = {
  name: "06. Owner Quotes & Negotiations",
  item: [
    makeReq({
      name: "List Owner Quotes",
      method: "GET",
      urlPath: "api/v1/quotes/owner",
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
      description: "Fetches details of a quote request."
    }),
    makeReq({
      name: "Reply to Quote",
      method: "POST",
      urlPath: "api/v1/quotes/:id/reply",
      pathVariables: [{ key: "id", value: "{{quoteId}}", description: "Quote UUID" }],
      body: { quotedAmount: 95000, message: "Includes basic stage decor and lighting." },
      description: "Sends an initial quote offer to the customer."
    }),
    makeReq({
      name: "Counter Quote Offer",
      method: "POST",
      urlPath: "api/v1/quotes/:id/counter",
      pathVariables: [{ key: "id", value: "{{quoteId}}", description: "Quote UUID" }],
      body: { quotedAmount: 90000, message: "Final best price." },
      description: "Sends a counter-offer on an active quote."
    }),
    makeReq({
      name: "Accept Quote",
      method: "POST",
      urlPath: "api/v1/quotes/:id/accept",
      pathVariables: [{ key: "id", value: "{{quoteId}}", description: "Quote UUID" }],
      description: "Accepts the quote offer."
    }),
    makeReq({
      name: "Reject Quote",
      method: "POST",
      urlPath: "api/v1/quotes/:id/reject",
      pathVariables: [{ key: "id", value: "{{quoteId}}", description: "Quote UUID" }],
      body: { reason: "Dates not available" },
      description: "Rejects the quote request."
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
      body: { message: "We can include valet parking as well." },
      description: "Posts a message in the quote thread."
    }),
    makeReq({
      name: "List Quote Attachments",
      method: "GET",
      urlPath: "api/v1/quotes/:id/attachments",
      pathVariables: [{ key: "id", value: "{{quoteId}}", description: "Quote UUID" }],
      description: "Lists attachments uploaded to a quote."
    })
  ]
};

const couponFolder = {
  name: "07. Vendor Coupons",
  item: [
    makeReq({
      name: "List My Coupons",
      method: "GET",
      urlPath: "api/v1/coupons",
      description: "Lists coupons created by the authenticated vendor.",
      testScript: [
        "if (pm.response.code === 200) {",
        "    const res = pm.response.json();",
        "    const items = res.data && (res.data.content || res.data.items || res.data);",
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
        code: "HALL10",
        description: "10% off on weekday hall bookings",
        discountType: "PERCENTAGE",
        discountValue: 10,
        maxDiscount: 5000,
        minBookingAmount: 20000,
        facilityId: "{{facilityId}}",
        validFrom: "2026-01-01T00:00:00Z",
        validUntil: "2026-12-31T23:59:59Z",
        usageLimit: 100
      },
      description: "Creates a vendor-owned coupon for a specific facility or all owned facilities.",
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
      pathVariables: [{ key: "id", value: "{{couponId}}", description: "Coupon ID" }],
      body: {
        code: "HALL10",
        description: "Updated 12% off on weekday bookings",
        discountType: "PERCENTAGE",
        discountValue: 12,
        maxDiscount: 6000,
        minBookingAmount: 20000,
        usageLimit: 150
      },
      description: "Updates an owned coupon."
    }),
    makeReq({
      name: "Delete Vendor Coupon",
      method: "DELETE",
      urlPath: "api/v1/coupons/:id",
      pathVariables: [{ key: "id", value: "{{couponId}}", description: "Coupon ID" }],
      description: "Deletes an owned coupon."
    })
  ]
};

const paymentPolicyFolder = {
  name: "08. Facility Payment Policy",
  item: [
    makeReq({
      name: "Get Facility Payment Policy",
      method: "GET",
      urlPath: "api/v1/facilities/:facilityId/payment-policy",
      pathVariables: [{ key: "facilityId", value: "{{facilityId}}", description: "Facility UUID" }],
      description: "Reads payment & cancellation policy override for a facility."
    }),
    makeReq({
      name: "Update Facility Payment Policy",
      method: "PUT",
      urlPath: "api/v1/facilities/:facilityId/payment-policy",
      pathVariables: [{ key: "facilityId", value: "{{facilityId}}", description: "Facility UUID" }],
      body: {
        advancePercent: 40,
        minAdvanceAmount: 5000,
        maxAdvanceAmount: 150000,
        balanceDueHoursBeforeEvent: 48,
        cancellationWindowHours: 120,
        cancellationPenaltyPercent: 20
      },
      description: "Sets or updates payment policy override for an owned facility."
    })
  ]
};

collection.item = [
  authFolder,
  vendorProfileFolder,
  facilityFolder,
  inventoryFolder,
  mediaFaqFolder,
  bookingFolder,
  quoteFolder,
  couponFolder,
  paymentPolicyFolder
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
