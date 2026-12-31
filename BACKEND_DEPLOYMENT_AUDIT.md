# Backend (`backendvenue`) — Full Deep Scan & Deployment Audit (Hinglish)

Yeh report `C:\hotel\backendvenue\marriage-hall-booking` Go backend ko memory rules aur production deployment readiness ke hisaab se scan karke simple Hinglish mein banayi gayi hai.

---

## Quick Status Summary
- **Go Tests (`go test ./...`):** Zyadatar packages (`payment`, `booking`, `auth`, `facility`, `user`, `security`, etc.) pass hain, lekin **`internal/contactus/handler`** ke `2` tests (`TestAdminUpdate_Success`, `TestAdminUpdate_InvalidTransition_Returns400`) **`405 Method Not Allowed`** par fail ho rahe hain.
- **Production Deployment:** Abhi live production deployment se pehle neeche diye gaye **Critical blockers** fix karne zaroori hain (especially `Dockerfile` SSL certificates, Cashfree env validation, aur missing route registrations).
---

## 1. Critical Deployment & Production Blockers

1. **Docker Image mein `ca-certificates` Missing Hai (`CRITICAL`):**
   - [Dockerfile](file:///c:/hotel/backendvenue/marriage-hall-booking/Dockerfile#L12-L14) `alpine:3.22` mein sirf `tzdata` install karta hai, **`ca-certificates` nahi**.
   - **Impact:** Container ke andar se saari outbound HTTPS calls (**Cashfree PG API, Google OAuth, AWS S3, Twilio, WhatsApp, FCM**) TLS certificate error (`x509: certificate signed by unknown authority`) par fail ho jayengi.

2. **Production Env & Validation mein Cashfree + Google OAuth Missing (`CRITICAL`):**
   - [.env.production.example](file:///c:/hotel/backendvenue/marriage-hall-booking/.env.production.example#L1-L96) mein `CASHFREE_ENV`, `CASHFREE_BASE_URL`, `CASHFREE_CLIENT_ID`, `CASHFREE_CLIENT_SECRET`, `CASHFREE_WEBHOOK_SECRET`, `CASHFREE_APP_ID`, aur `GOOGLE_CLIENT_ID` diye hi nahi gaye hain.
   - [validate.go](file:///c:/hotel/backendvenue/marriage-hall-booking/pkg/config/validate.go#L29-L107) (`Config.Validate()`) production startup par Cashfree keys ya Google Client ID validate nahi karta.
   - **Impact:** Agar production `.env` mein Cashfree keys chhoot gayin, to server bina error diye start ho jayega aur **MockPaymentProvider** par chalega!

3. **`MockPaymentProvider` Default Fallback & Signature Bypass (`CRITICAL Security`):**
   - [service.go](file:///c:/hotel/backendvenue/marriage-hall-booking/internal/payment/service/service.go#L34-L36) aur [main.go](file:///c:/hotel/backendvenue/marriage-hall-booking/cmd/api/main.go#L218-L228): Agar `CASHFREE_CLIENT_ID` ya `CASHFREE_CLIENT_SECRET` blank ho, to backend `MockPaymentProvider` use karta hai.
   - [cashfree.go](file:///c:/hotel/backendvenue/marriage-hall-booking/internal/payment/service/cashfree.go#L396-L452) mein mock provider `"mock-valid-signature"` / `"test-sig"` accept kar leta hai — matlab koi bhi fake webhook bhej kar booking PAID mark kar sakta hai agar production mein keys missing hon.

4. **`payment_policies` Unique Constraint Bug (`HIGH`):**
   - [068_payment_policies.sql](file:///c:/hotel/backendvenue/marriage-hall-booking/internal/migrations/068_payment_policies.sql#L14-L43) aur [service.go](file:///c:/hotel/backendvenue/marriage-hall-booking/internal/payment/service/service.go#L605): `UNIQUE (scope, facility_id)` mein `NULLS NOT DISTINCT` nahi hai.
   - PostgreSQL mein `NULL != NULL` hota hai, isliye `MARKETPLACE` (`facility_id = NULL`) policy update karne par `ON CONFLICT` match nahi hota aur har update par duplicate row ban sakti hai.

5. **Go Server Timeouts vs 200MB Video Upload (`MEDIUM`):**
   - [DEPLOY.md](file:///c:/hotel/backendvenue/marriage-hall-booking/DEPLOY.md#L303-L304) nginx par 200MB upload aur `300s` timeout allow karta hai, par [main.go](file:///c:/hotel/backendvenue/marriage-hall-booking/cmd/api/main.go#L424-L425) mein Go server par `ReadTimeout: 60s` aur `WriteTimeout: 30s` laga hai — badi video uploads timeout par kat sakti hain.

6. **CORS / TLS Validation Gaps (`MEDIUM`):**
   - [validate.go](file:///c:/hotel/backendvenue/marriage-hall-booking/pkg/config/validate.go#L71-L79) production mein empty `CORS_ORIGINS`, `127.0.0.1`, ya `http://` origins ko block nahi karta.

---

## 2. Unregistered Routes & App Parity Issues (Code Likha Hai, Route Missing Hai)

1. **`GET /api/v1/users/me` Missing (`HIGH` — App `My Account` Fail):**
   - [internal/user/handler/handler.go](file:///c:/hotel/backendvenue/marriage-hall-booking/internal/user/handler/handler.go#L26-L51) mein `h.get` function bana hua hai, par `Register(mux)` mein `get("GET /api/v1/users/me", h.get)` add nahi hai — isliye **`405 Method Not Allowed`** aata hai.
   - Saath hi `/api/v1/users/me/avatar` route backend mein nahi hai aur `PUT /api/v1/users/me` (`updateReq`) sirf `firstName, lastName, bio` accept karta hai (`email`, `phoneNumber`, `avatarUrl` nahi).

2. **`PUT /api/v1/contact-us/{id}` Missing (`go test` Fail):**
   - [internal/contactus/handler/handler.go](file:///c:/hotel/backendvenue/marriage-hall-booking/internal/contactus/handler/handler.go#L42-L63) mein `/api/contact-us/{id}` registered hai, par `/api/v1/contact-us/{id}` missing hai — isliye `internal/contactus/handler` ke 2 unit tests fail ho rahe hain (`405`).

3. **Doosre Unregistered Handlers (Dead/Unwired Endpoints):**
   - **Booking:** `createHotel` ([handler.go](file:///c:/hotel/backendvenue/marriage-hall-booking/internal/booking/handler/handler.go#L361)) aur `quote` ([quote.go](file:///c:/hotel/backendvenue/marriage-hall-booking/internal/booking/handler/quote.go#L52)) `Register(mux)` mein wired nahi hain.
   - **Facility:** `myHotels`, `myHalls`, `getFacilityEvents`, `listAddons`, `getAdvanceRule`, aur media ke `setCover`/`reorderImages`/`addVideo`/`deleteVideo` handlers register nahi hain (`PUT /api/v1/halls/{id}` aur `DELETE /api/v1/hotels/{id}` bhi missing hain).
   - **Search:** `autocomplete`, `suggestions`, `similar`, `recordView`, `recentlyViewed`, `trending`, `popularCities` handlers `Register` mein nahi hain ([search handler](file:///c:/hotel/backendvenue/marriage-hall-booking/internal/search/handler/handler.go#L459-L655)).
   - **Support, Feedback, PrivacyPolicy:** Support public `GET`, Feedback `getByID/summary/update`, aur PrivacyPolicy `getByID/activate/deactivate` registered nahi hain.

4. **Frontend Method/Path Mismatches (App vs Backend):**
   - **Notifications:** Backend `PUT` use karta hai (`/api/v1/notifications/read-all`, `/{id}/read`), jabki app `PATCH`/`POST` bhejta hai (`405`).
   - **Help FAQs & Messages:** Backend public FAQs `/api/v1/public/faqs` par deta hai (`/api/v1/help/faqs` par nahi); aur `GET /api/v1/help/messages` sirf super-admin route par hai.
   - **Reviews:** Backend `GET /api/v1/reviews/my-reviews` deta hai, app pehle `POST` try karta hai (`405`).

---

## 3. Cashfree Payment, Security & Logic Bugs

1. **Authorization Bug — Owner Blocked Venue Ko Khud Unblock Kar Sakta Hai (`HIGH Security`):**
   - [media.go](file:///c:/hotel/backendvenue/marriage-hall-booking/internal/facility/handler/media.go#L465-L517) mein `unblock` admin-only hai, par `POST /api/v1/facilities/{id}/block` sirf owner check karta hai aur `{"action":"UNBLOCK"}` ya empty body par `BLOCKED` listing ko wapas `APPROVED` kar deta hai!

2. **Hardcoded `apnavenues.com` Fallback (`cashfree.go:164-168`, `config.go:74`):**
   - Empty ya `localhost` `PUBLIC_BASE_URL` hone par backend `https://apnavenues.com/payments/return` (jo route backend mein exist hi nahi karta) aur `https://apnavenues.com/api/v1/payments/webhook` use kar leta hai.
   - Missing customer phone/email ke liye `"9999999999"` aur `"user<id>@example.com"` bheja jata hai ([cashfree.go](file:///c:/hotel/backendvenue/marriage-hall-booking/internal/payment/service/cashfree.go#L131-L160)).

3. **25% Confirmation Threshold Policy se Linked Nahi Hai:**
   - [service.go](file:///c:/hotel/backendvenue/marriage-hall-booking/internal/payment/service/service.go#L424-L425) mein `(paid_amount + $2) >= ROUND(total_amount * 0.25, 2)` SQL mein hardcoded hai. Agar admin kisi venue ke liye alag `advance_percent` set kare, to bhi 25% threshold chalega.

4. **Cashfree Webhook / Refund / DB Lock Edge Cases:**
   - **Pending Refunds Stuck:** Agar Cashfree refund `PENDING` status de, to backend mein `REFUND_STATUS_WEBHOOK` handling ya background refund sync nahi hai ([service.go](file:///c:/hotel/backendvenue/marriage-hall-booking/internal/payment/service/service.go#L527-L560)).
   - **`cf_payment_id` Type Issue:** [handler.go](file:///c:/hotel/backendvenue/marriage-hall-booking/internal/payment/handler/handler.go#L142) string assertion karta hai; agar Cashfree `cf_payment_id` number bheje to blank ho jayega.
   - **External HTTP Call Inside `FOR UPDATE` Lock:** `Create` aur `Refund` DB row lock pakad kar Cashfree API call karte hain (`15s` HTTP timeout vs `5s` DB `lock_timeout`).
   - **Webhook Timestamp Check:** [cashfree.go](file:///c:/hotel/backendvenue/marriage-hall-booking/internal/payment/service/cashfree.go#L345-L382) `x-webhook-timestamp` ki freshness verify nahi karta aur `webhookSecret` fail hone par `apiSecret` fallback try karta hai.

5. **Seeded / Placeholder Data & Migration Numbering:**
   - [026_seed_admin_user.sql](file:///c:/hotel/backendvenue/marriage-hall-booking/internal/migrations/026_seed_admin_user.sql#L12-L16) mein `admin@example.com` / `Admin@123` seed hota hai (`main.go:110` production startup block karta hai agar password change na ho).
   - [043_app_settings.sql](file:///c:/hotel/backendvenue/marriage-hall-booking/internal/migrations/043_app_settings.sql#L27-L28) aur [052_create_privacy_policies.sql](file:///c:/hotel/backendvenue/marriage-hall-booking/internal/migrations/052_create_privacy_policies.sql#L19) mein placeholder `support@tripfactory.travel` / `+91 80 4000 0000` hai.
   - `internal/migrations/` mein duplicate `050_` prefix files hain (`050_platform_coupons.sql`, `050_review_approval_status.sql`).

---

## 4. Test Suite Gaps
- **`internal/contactus/handler`:** 2 failing tests (`405 Method Not Allowed`).
- **Integration & Security Tests Skipped:** DB (`TEST_DATABASE_URL`), Redis, aur live server (`tests/security/security_test.go`) tests bina env setup ke skip ho jate hain — deploy se pehle real Postgres + Redis ke saath run karna zaroori hai.
