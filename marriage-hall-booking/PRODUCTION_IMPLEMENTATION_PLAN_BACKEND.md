# Production Implementation Plan — Backend (`c:\hotel\backendvenue\marriage-hall-booking`) [Hinglish]

> **Scope & Goal:** Yeh document Go backend (`c:\hotel\backendvenue\marriage-hall-booking`) ke pure line-by-line audit ke baad banaya gaya hai. Iska goal hai: **Zero Security Breaks**, **Atomic Financial & Booking Integrity**, **Consistent RBAC (`ROLE_SUPER_ADMIN` / `ROLE_ADMIN`)**, **Zero 500 Internal Leaks**, aur **Production-Ready Reliability**.

---

## Phase 1: Critical Payment, Booking & Revenue Security Fixes

### 1. Cashfree Payment Webhook PostgreSQL `ROUND(double precision, integer)` Crash (500 on Every Payment!)
- **Files & Lines:** `internal/payment/service/service.go` (L554-L561)
- **Kya Bug Hai:** `HandleWebhook` SQL query `ROUND(paid_amount + $2, 2) >= $4` chalata hai jahan `paid_amount` `DECIMAL(10,2)` (`numeric`) hai aur pgx `$2` (`float64`) ko `float8` (`double precision`) bind karta hai. PostgreSQL mein `numeric + float8` `double precision` banta hai, aur **`ROUND(double precision, integer)` exist hi nahi karta** (`SQLSTATE 42883`) — jisse har `SUCCESS` webhook aur `Sync` call 500 error se crash hota hai!
- **Expected Result:** Payment completion query cleanly `numeric` cast use kare (`ROUND((paid_amount + $2)::numeric, 2) >= $4::numeric`), aur 25%+ advance payment par booking `PENDING` se `CONFIRMED` smoothly transition ho.
- **Implementation Steps:**
  1. `internal/payment/service/service.go` L554-561 mein `(paid_amount + $2)::numeric` aur `$4::numeric` cast add karein.
  2. Integration test real Postgres (ya SQL query check) par `HandleWebhook` + `Sync` `25%` aur `100%` payments ke saath chalayein.
- **Edge Tests:** Exact 25% threshold (`2500.00` on `10000.00`), fractional paise rounding (`3333.33`), `24.99%` stays `PENDING`.

### 2. `Payment.Create` `singleflight` IDOR Bypass, Stale Pending Reuse & Unverified Cashfree Amounts
- **Files & Lines:**
  - `internal/payment/service/service.go` (L232-L247, L281, L300-L307, L369-L380, L506-L567, L760, L838, L1032-L1056)
  - `internal/payment/handler/handler.go` (L246-L264, L349)
  - `internal/payment/service/cashfree.go` (L211, L315, L464-L470, L481-L534)
- **Kya Bug Hai:**
  1. **IDOR via `singleflight` (L232-247):** `s.createGroup.Do(bookingID, ...)` sirf `bookingID` par keyed hai (`userID` missing). Jab owner ka order create in-flight ho, koi doosra user same `bookingID` bhejkar owner ka `Payment` (`checkoutUrl`/`paymentSessionId`) receive kar sakta hai! Saath hi caller 1 ka `ctx` cancel hone par caller 2 bhi fail hota hai.
  2. **Gateway Amount/Currency Ignored (L506-567, L1039-1056):** `HandleWebhook` aur `Sync` Cashfree se aane wale `p.Amount` / `status.Amount` aur currency ko DB `payments.amount` se compare hi nahi karte.
  3. **Late Webhook on Cancelled/Expired Booking (L541-561):** Cancelled/expired booking par late `SUCCESS` webhook aane par bhi `paid_amount` increment ho jata hai bina refund flag/initiate kiye.
  4. **Mock Secret Hardcode (`cashfree.go` L464-470):** `MockPaymentProvider.VerifyWebhook` configured `PAYMENT_WEBHOOK_SECRET` ignore karke hardcoded `"mock-cashfree-secret"` check karta hai, aur `Refund`/`SyncRefund`/`Sync` `!s.isMock()` check nahi karte.
  5. **1-Second Order ID Collision & Unescaped `orderID` (`cashfree.go` L211, L315):** `ord_<id>_<unix_sec>` same second retry par collide hota hai; `GetOrderStatus` mein `url.PathEscape(orderID)` missing hai; `handler.go` `refund` `reason <= 255` validate nahi karta; unhandled webhook statuses (`VOID`, `FLAGGED`) 400 retry storm banate hain.
- **Expected Result:**
  - `Create` ownership check `singleflight` se pehle ya `bookingID:userID` key par ho; `ctx` detached (`context.WithoutCancel`) ho; stale `PENDING` payment amount mismatch par reuse na ho.
  - Webhook aur `Sync` `math.Abs(gatewayAmount - dbAmount) <= 0.01` aur `currency == "INR"` verify karein; cancelled/expired bookings par late payment flag/auto-refund ho.
  - `MockPaymentProvider` real `webhookSecret` use kare aur real `CASHFREE` orders par mock reconciliation reject ho.
  - `merchantOrderID` mein random hex suffix aur `GetOrderStatus` mein `url.PathEscape` ho.
- **Edge Tests:** Concurrent `Create` by owner + attacker (`403` for attacker); Cashfree webhook amount mismatch (`< payments.amount`) rejected; late payment on `CANCELLED` booking; retry payment within same second.

### 3. `PaymentPolicy` Invalid UUID 500, Ownership Check & Explicit Zero-Advance Support
- **Files & Lines:**
  - `internal/payment/handler/policy.go` (L32-L39, L55-L112)
  - `internal/payment/service/policy.go` (L34-L75, L134-L153)
- **Kya Bug Hai:**
  1. `GET /api/v1/payment-policies?bookingId=invalid` UUID validate kiye bina Postgres query chalata hai -> **500 `INTERNAL_ERROR`**, aur ownership check nahi karta (kisi bhi user ke booking ki policy leak).
  2. `Policy.normalized()` negative `MinAdvanceAmount`/`MaxAdvanceAmount` ya `Min > Max` nahi rokta; `IsZero()` explicit `0%` advance policy ko unset samajhkar `25%` default se override kar deta hai.
- **Expected Result:** `bookingId` UUID + booking ownership/admin verify ho; negative/inverted advance bounds reject hon; explicit `0%` policy preserve ho.
- **Edge Tests:** Invalid `bookingId` -> `400`; unrelated user -> `403`; `minAdvance > maxAdvance` -> `400`.

### 4. Hotel Hourly Multi-Day Pricing Exploit, Zero-Price Bookings & Quote Parity
- **Files & Lines:**
  - `internal/booking/service/service.go` (L86-L88, L132, L168-L212, L302-L305, L445-L599)
  - `internal/booking/handler/quote.go` (L25-L28, L165-L182, L271-L285, L336)
- **Kya Bug Hai:**
  1. **Multi-Day Hourly Exploit (`service.go` L183-203 & `quote.go` L165-182):** Hotel mein `hourly_booking_enabled = TRUE` ho aur `startTime`/`endTime` match kare to `total = pkgPrice` bina `days` se multiply kiye aur bina `slotType == HOURLY` check kiye set hota hai — 14 din ki booking ek 3-hour slot ke daam par ho jati hai!
  2. **Zero-Price Booking Allowed (`service.go` L204-208):** Agar `base_price_per_day IS NULL` ho aur hourly/package na ho to `total = 0.0` par booking create ho jati hai!
  3. **Quote vs Booking Mismatch (`quote.go` L271-273):** Quote `2%` service fee + `18%` GST add karta hai jabki `CreateVenueBooking` 0 fee/GST charge karta hai; `quote.go` Hotel par bhi `hall_availability` check karta hai, `FULL_DAY` overlap aur `BLOCKED` slots ignore karta hai, aur `days = end - start + 1` use karta hai.
- **Expected Result:**
  - Hourly package pricing sirf `days == 1` (same-day `HOURLY` slot) par apply ho; `total <= 0` reject ho (`400 PRICE_NOT_CONFIGURED`).
  - Quote aur Checkout ek shared pricing & availability function use karein taaki preview aur final amount 100% match karein.
- **Edge Tests:** Multi-day hotel with `startTime`/`endTime` matching 3h package -> rejected or priced per day/night; facility with `NULL` `base_price_per_day` -> `400`; quote total === booking `totalAmount`.

### 5. Booking Input Validation 500s, `coupon_code` Overflow, `BLOCKED` Slot Clash & Cancel/Decide Bugs
- **Files & Lines:**
  - `internal/booking/handler/handler.go` (L192-L276, L343-L438, L488)
  - `internal/booking/handler/decide.go` (L56-L74, L117)
  - `internal/booking/service/decide.go` (L26-L75)
  - `internal/booking/service/service.go` (L298, L559, L634-L649)
  - `internal/booking/repository/repository.go` (L191, L215, L379, L433-L456, L585, L875, L881-L914)
- **Kya Bug Hai:**
  1. `PackageIDs` / `room.RoomTypeID` invalid UUIDs aur oversized `GuestName`/`GuestEmail`/`GuestPhone` Postgres **500** crash karte hain; duplicate `PackageIDs`/`RoomLine` double-charge hote hain.
  2. Two coupons apply hone par `bookings.coupon_code` (`VARCHAR(50)`) overflow hokar **500** deta hai.
  3. `CreateHallBooking` (`repository.go` L434-440) clash check sirf `status = 'BOOKED'` dekhta hai — `status = 'BLOCKED'` ignore karta hai (blocked `FULL_DAY` par `MORNING` book ho jata hai!), aur `HOURLY` slot collision/overlap galat hai.
  4. `Decide` (`decide.go`) `SetStatus` ko `b.ID` ki jagah raw `bookingID` (`BK-...`) bhejkar **500** crash karta hai, paid booking reject par refund nahi karta, aur `confirm`/`reject` chunked body (`ContentLength == -1`) skip karte hain.
  5. `Cancel` (`service.go` L634-649) facility owner ko bhi `/cancel` allow karta hai, past bookings cancel karne deta hai, aur `CONFIRMED` + `paid_amount > 0` par koi refund calculate/initiate nahi karta.
  6. Pagination `NewPaged(..., 1, ...)` off-by-one, ignored `rows.Err()` / `EnrichUsers`, aur unbounded `ExpireHolds`.
- **Expected Result:**
  - Sabhi UUIDs, guest fields, aur duplicate IDs validate hon; `bookings.coupon_code` migration se widen (`VARCHAR(120)`) ho.
  - `CreateHallBooking` mein `status IN ('BOOKED', 'BLOCKED')` aur proper `HOURLY` time-window overlap check ho.
  - `Decide` `b.ID` use kare + paid reject par refund trigger kare; `Cancel` sirf customer/admin ko allow ho aur cancellation policy refund flow chalaye.

---

## Phase 2: Auth, JWT, Config, Middleware & Worker Security Fixes

### 6. `VerifyOtp`, `ResendOtp` & `LoginWithGoogle` Auth Bypass / Pre-Hijacking Fixes
- **Files & Lines:**
  - `internal/auth/service/auth.go` (L203-L246, L336-L415, L455-L493, L534, L577-L584)
  - `internal/auth/handler/handler.go` (L128-L161, L198-L281, L292)
  - `internal/auth/repository/user.go` (L35-L44)
  - `internal/auth/repository/token.go` (L18-L47, L107-L116)
  - `internal/auth/service/otp.go` (L103-L165)
  - `internal/auth/service/token.go` (L65-L109)
- **Kya Bug Hai:**
  1. **`VerifyOtp` & `ResendOtp` Bypass `canSignIn`:** `SUSPENDED`, `INACTIVE`, aur `is_deleted` users OTP verify/resend karke active JWT + refresh tokens paa sakte hain; `FindByIdentifier` `is_deleted = FALSE` filter nahi karta.
  2. **6-Digit `PASSWORD_RESET` via `/otp/resend`:** `ResendOtp` `OtpPasswordReset` allow karke 256-bit reset token ko 6-digit OTP se bypass karne deta hai.
  3. **Google Pre-Hijacking (`LoginWithGoogle`):** Unverified `PENDING_VERIFICATION` account se `google_id` link karte waqt `password_hash` clear nahi hota — attacker ka set kiya password active rehta hai; deleted account mutate hota hai; `AccountLockedUntil` check/clear nahi hota; empty `sub` ya >100-char Google `fullName` crash/collision deta hai.
  4. **Case Mismatch, Race & 500s:** `otp_verification` queries `LOWER()`/trim nahi kartin; `otp.store()` concurrent resends par 60s cooldown/5-hr cap bypass hone deta hai; `createAccount` duplicate race `23505` -> 500 deta hai; `User-Agent` >500 chars -> 500; `Rotate` token insert se pehle purana burn karta hai; `Revoke` (`/logout`) `revoked_before:userID` update karke user ke sabhi devices kill karta hai aur stale refresh replay se dobara invalidate karne deta hai.
- **Expected Result:**
  - `canSignIn` + `!u.IsDeleted` enforce ho `VerifyOtp`, `ResendOtp`, `ForgotPassword`, aur `Me()` mein; `ResendOtp` `OtpPasswordReset` reject kare.
  - `LoginWithGoogle` `PENDING_VERIFICATION` linking par `password_hash = NULL` set kare, `sub` non-empty require kare, aur `fullName` 100 runes par truncate kare.
  - `Rotate` atomic DB transaction mein chale; `RevokeRefreshTokenByHash` `AND revoked = FALSE` check kare; targets lowercase+trimmed hon; `User-Agent` 500 chars par clamp ho.

### 7. `pkg/jwt`, `pkg/validate`, `pkg/middleware`, `pkg/notify` & `pkg/config` Hardening
- **Files & Lines:**
  - `pkg/jwt/jwt.go` (L61-L72, L100-L126)
  - `pkg/validate/validate.go` (L15-L105)
  - `pkg/middleware/auth.go` (L55-L126), `ratelimit.go` (L39-L85), `observability.go` (L51-L92), `base.go` (L26-L34)
  - `pkg/httpx/clientip.go` (L17, L46-L85)
  - `pkg/notify/notify.go` (L89-L116, L163-L174), `fcm.go` (L102-L122)
  - `pkg/config/config.go` (L55-L75, L129-L199), `validate.go` (L49-L79)
- **Kya Bug Hai:**
  1. **`bcrypt` >72-Byte 500 Crash (`validate.go` L89-93):** Password validation `100` bytes allow karta hai jabki `bcrypt.GenerateFromPassword` >72 bytes par `ErrPasswordTooLong` -> **500** deta hai.
  2. **`RateLimitDisabled` Read at Init + Prefix Collision (`ratelimit.go` L39, L52):** `os.Getenv("RATE_LIMIT_DISABLED")` `.env` load se pehle evaluate hota hai; `/api/v1/auth/register` prefix `/register/verify-email` aur `/verify-phone` ko match karke registration quota khatam kar deta hai; `/api/contact-us` `10/hr` bucket bypass karta hai.
  3. **SMTP Subject CR/LF Injection (`notify.go` L109-110):** Facility name mein `\r\n` hone par email headers inject ho sakte hain; `smtp.SendMail` par `ctx` timeout nahi hai; `truncate` UTF-8 bytes kaat-ta hai; `fcmSender.accessToken` short-lived request `ctx` store karta hai aur race condition rakhta hai.
  4. **JWT & Config:** `Signer.Parse` header `alg == "HS256"` check nahi karta aur `iatMs == 0` tokens falsely revoke ho sakte hain; `Config.Validate()` raw char length vs `NewSigner` decoded base64 byte length mismatch hai; `loadDotEnv` container env vars overwrite karta hai; `LOG_OTP_CODES` non-prod mein `"true"` default hota hai; `DatabaseURL` unescaped password use karta hai.
  5. **Middleware/IP:** `statusWriter` mein `Unwrap()` missing hai; `CORS` always `Vary: Origin` nahi bhejta; `ClientIP` multi-hop XFF right-to-left untrusted IP walk nahi karta.
- **Expected Result:**
  - `Password` max 72 bytes enforce ho; `RateLimitDisabled` runtime config se read ho aur exact normalized route buckets use hon.
  - SMTP headers `\r`/`\n` strip/reject hon; `fcmSender` `sync.Once` + `context.Background()` use kare.
  - `Signer.Parse` header `alg` check kare; `loadDotEnv` process env vars protect kare; `LOG_OTP_CODES` `"false"` default ho.

### 8. `cmd/api`, `cmd/worker` & Public Spool Exposure Fixes
- **Files & Lines:**
  - `cmd/api/main.go` (L200-L235, L276, L435-L459)
  - `cmd/worker/main.go` (L72-L139, L177-L178, L237-L259)
  - `cmd/worker/media.go` (L50-L95)
  - `pkg/storage/spool.go` (L18, L68-L74)
- **Kya Bug Hai:**
  1. **`CASHFREE_WEBHOOK_SECRET` Crash (`main.go` L218-235):** `main()` sirf `cfg.WebhookSecret` pass karta hai, isliye sirf `CASHFREE_WEBHOOK_SECRET` set hone par prod startup crash hota hai; non-prod mein `cfg.AllowMockPayment` ignore hota hai.
  2. **Public Spool Exposure (`main.go` L276 & `spool.go` L18):** `GET /uploads/` `uploads/spool/` ko bhi bina auth publicly serve karta hai!
  3. **Timeouts & Shutdown:** `WriteTimeout: 30s < ReadTimeout: 60s` uploads abort karta hai; post-commit audit/notify request `ctx` use karte hain; worker loops `wg` mein tracked nahi hain (`db.Close()` mid-query); `mediaUploader` redelivery par `'READY'` row ko `'FAILED'` overwrite kar deta hai aur raw S3 error DB mein likhta hai; `cmd/worker` mein `seededAdminHash` guard missing hai.
- **Expected Result:** Resolved webhook secret + `AllowMockPayment` wire hon; spool directory `uploads/` ke bahar move ho; `WriteTimeout >= ReadTimeout` aur `context.WithoutCancel` use ho; `markFailed` `AND status <> 'READY'` guard kare aur symlinks resolve hon.

---

## Phase 3: RBAC Parity, Uploads, Sanitization & Remaining Module Fixes

### 9. Global `ROLE_SUPER_ADMIN` Parity Across All Handlers
- **Files & Lines:**
  - `internal/facility/handler/handler.go` (L414, L560)
  - `internal/admin/handler/handler.go` (L71), `facility.go` (L41)
  - `internal/vendors/handler/handler.go` (L36)
  - `internal/support/handler/handler.go` (L38)
  - `internal/coupon/handler/handler.go` (L89, L115, L577)
  - `internal/quote/handler/handler.go` (L133, L773, L1036)
  - `internal/review/handler/handler.go` (L266), `admin.go` (L30)
  - `internal/notification/handler/handler.go` (L209)
- **Kya Bug Hai:** `055_create_help_center_messages.sql` `ROLE_SUPER_ADMIN` seed karta hai, lekin upar wale sabhi modules sirf `ROLE_ADMIN` check karte hain — jisse Super Admin ko 403/404 milta hai!
- **Expected Result:** Sabhi admin guards mein `middleware.RequireRole(domain.RoleAdmin, domain.RoleSuperAdmin)` / `isAdminOrSuper` use ho.

### 10. `facility/` Media, Upload Decompression Bomb, Compare & Inventory Fixes
- **Files & Lines:**
  - `internal/facility/handler/handler.go` (L178-L327, L458-L531, L571-L598, L660-L772)
  - `internal/facility/handler/media.go` (L63-L193, L291-L362, L433-L567)
  - `internal/facility/handler/upload.go` (L84-L88, L237-L278), `imagecompress.go` (L30-L47)
  - `internal/facility/handler/compare.go` & `service/compare.go`
  - `internal/facility/handler/events.go`, `faq.go`, `inventory.go`, `cancellation.go`
  - `internal/facility/repository/repository.go` (L555-L703, L736-L775, L1056-L1073, L1726-L1749)
- **Kya Bug Hai:**
  1. **Image Bomb OOM (`imagecompress.go` L30-47 & `media.go` L358-362):** `image.Decode` bina `DecodeConfig` dimension limit ke OOM crash kara sakta hai (aur EXIF orientation strip hota hai); `ParseMultipartForm(200<<20)` 200 MB RAM allocate karta hai.
  2. **XSS URLs & Broken Atomic Create/Update:** `createWithType` `validate.URL` + `MaxLength(500)` skip karta hai aur failed uploads par 0-image facility `201` bana deta hai; `update` `StarRating`/`BasePricePerDay` validate nahi karta, `req.Type` par trust karke Hall par hourly booking enable karne deta hai, aur `hourlyBookingEnabled: false` disable nahi kar paata.
  3. **Media & Block/Unblock (`media.go`):** Inline upload failure par bhi `200 OK` return hota hai (`is_cover` clear hone ke baad); spooled file leak hota hai; `reorder` duplicates/foreign IDs ignore karta hai; `block`/`unblock` `REJECTED`/`PENDING` facilities ko `APPROVED` bana sakta hai aur audit/notify skip karta hai.
  4. **Compare, Inventory & Repo:** `compare` duplicate DB calls + `svc.Compare` error swallow + case-sensitive UUID check + unvalidated JSON `lat`/`lng`; `inventory.go` Hall par hourly packages allow karta hai aur `23505` -> 500 deta hai; `PopulateDiscounts` facility discount override hone par bhi stale `AdminDiscountCouponCode` chhod deta hai; `imagesOf`/`AllImagesOfMany` `FAILED` images return karte hain.
- **Expected Result:** `DecodeConfig` pixel cap + EXIF fix; bounded `ParseMultipartForm(16<<20)`; strict `validate.URL`; transactional create/update/inventory; `status <> 'FAILED'` filter; strict `block`/`unblock` state machine + audit.

### 11. `coupon/` Banner XSS File Bypass, Multipart Validation & Stacking Fixes
- **Files & Lines:** `internal/coupon/handler/handler.go` (L190-L294, L336-L499, L657-L704, L810-L830, L888-L1073, L1147-L1232, L1293-L1450)
- **Kya Bug Hai:**
  1. **Arbitrary File / XSS Upload (`processBannerImage` / `validateBannerFile`):** `http.DetectContentType` fail hone par `filepath.Ext` fallback (`xss.html` renamed `xss.png`) allow hota hai; base64 `data:image/` decoded bytes sniff nahi hote; plain URL strings `validate.URL` skip karke `javascript:` accept karti hain.
  2. **Silent Form Parse & Partial Update Overwrites:** `usageLimit=abc` silently `nil` (unlimited!) ban jata hai; `save` `appliesTo` ignore karta hai, omitted fields ko `NULL` overwrite karta hai, `isActive` ko silently `true` kar deta hai, aur ownership check se pehle foreign facility path par banner likh deta hai.
  3. **Race & Validation:** Admin single-active coupon limit non-atomic hai; `UsageLimit <= 0` / `MinBookingAmount < 0` / `len(Code) > 50` allowed hain; `validateCode` duplicate codes par `COUPON_LIMIT_EXCEEDED` deta hai aur `finalAmount` round nahi karta.
- **Expected Result:** Strict magic-byte sniffing (no extension fallback) + `validate.URL`; explicit `strconv` errors; atomic active-admin constraint; partial update support.

### 12. `vendors/`, `user/` & `recommendation/` Validation, `NaN`, FK 500 & Pagination Fixes
- **Files & Lines:**
  - `internal/vendors/handler/handler.go` (L180-L468)
  - `internal/user/handler/handler.go` (L86-L381), `dashboard.go` (L45-L70), `repository/repository.go` (L75-L174), `dashboard.go` (L108-L262)
  - `internal/recommendation/handler/handler.go` (L38-L100), `repository/repository.go` (L73-L218)
- **Kya Bug Hai:**
  1. **`vendors`:** `upsert` soft-deleted vendor par `500` crash deta hai aur whitespace name/unvalidated URLs accept karta hai; `updateKyc`/`updateBank` IFSC/URL/length validate nahi karte; `properties` pagination `totalElements = len(out)` galat deta hai; `dashboard` Admin user ke liye NULL scan **500** crash deta hai aur `is_deleted = FALSE`/refunds omit karta hai.
  2. **`user`:** `addFavourite` missing facility par FK `23503` **500** deta hai (`404` chahiye); `toggleFavourite` soft-deleted venue unfavourite nahi karne deta; `uploadAvatar` purani avatar file leak karta hai; `dashboard.go` `NaN` pass karta hai -> Postgres **500**, cover image `is_cover`/`status <> 'FAILED'` ignore karta hai, aur `TotalSpent` refunds omit karta hai.
  3. **`recommendation`:** `lat`/`lng`/`radiusKm = NaN` Postgres **500** deta hai; `GetRecommendations` overflow page par `total = 0` kar deta hai, `AmenitiesOfMany`/`ReviewsOfMany`/`PoliciesOfMany` load nahi karta, aur `nearbyIDsQuery` error swallow karta hai.
- **Expected Result:** `!(v >= min && v <= max)` (`NaN`-safe) + `geo.Parse`; `totalElements` true DB count; `404` on missing facility FK; full venue child-data hydration.

### 13. `search/` Hotel Budget/Sort, IST Timezone & Revoked Viewer Fixes
- **Files & Lines:** `internal/search/handler/handler.go` (L89-L100, L200-L289, L445-L524, L628-L663), `facets.go` (L106-L110), `availability.go` (L23-L92), `suggest.go` (L63-L185)
- **Kya Bug Hai:**
  1. `viewer` revoked JWT aur non-Bearer tokens accept karta hai.
  2. Hotel `base_price_per_day` `NULL` hone ki wajah se `minBudget`/`maxBudget`, `PRICE_LOW_TO_HIGH`/`HIGH`, aur `facets` price range sabhi Hotels ko exclude/break karte hain; comma-separated `?amenities=PARKING,WIFI` split nahi hota.
  3. `availability.go` UTC `time.Now()` use karta hai IST ke bajaye, `?date=...&endDate=...` mein `endDate` ignore karta hai, aur `HOURLY` hall slots + 0-room hotels galat check karta hai.
  4. `recordSearch` >200 char query par silently fail hota hai; `similar` deleted facilities par result deta hai; `popularCities` case-sensitive hai; plus **`MANUAL_TEST_PLAN.md` `SRCH-03` ke liye individual `DELETE /api/v1/search/recent/{term}` endpoint missing hai**.
- **Expected Result:** Hotel pricing coalesce (`room_types.base_price_per_night`), comma-split amenities, IST dates, revoked check in `viewer`, aur `DELETE /api/v1/search/recent/{term}` add karein.

### 14. `review/` & `notification/` Chasing Infinite Loop & Link-Prefetch Security Fixes
- **Files & Lines:**
  - `internal/review/handler/handler.go` (L56-L266), `admin.go` (L30-L288), `mine.go` (L58-L60)
  - `internal/notification/handler/handler.go` (L64-L86, L141-L163, L209, L238-L299), `feed.go` (L45-L75), `service/service.go` (L256-L438, L759-L800), `repository/repository.go` (L153-L265, L450-L524, L673-L710), `consumer/consumer.go` (L119-L279)
- **Kya Bug Hai:**
  1. **`review`:** `Title` >200 chars -> **500**; `summary` `rating_is_manual` ignore karta hai; `adminList` `?facilityId=` ignore karta hai; `adminCreate` missing FK -> **500**; `adminUpdate` omitted `title`/`comment` ko `NULL` wipe karta hai; `listMine` `FAILED` cover images filter nahi karta.
  2. **`notification` Infinite Retry Loop (`service.go` L397-438 & `repository.go` L188-265):** `ClaimDue` `attempts < maxAttempts` check nahi karta aur `MarkSent` chased (`OWNER`/`ADMIN`) rows ko kabhi terminal state par nahi laata — agar owner ACK na kare to reminders **forever** bheje jaate hain!
  3. **`notification` Link-Prefetch Hazard:** `GET /ack/{token}` aur `GET /decline/{token}` HTTP `GET` par state mutate karte hain (WhatsApp/Gmail link preview se auto-ACK/DECLINE!).
  4. **`notification` Geo & Feed:** `UsersNear` `lat/lng IS NULL` users ko bhi nearby blast bhejta hai; `Feed` keyset pagination same-timestamp notifications skip karti hai; `NotifySuperAdmins` idempotency key admin count par change hoti hai.
- **Expected Result:** `ClaimDue` & `MarkSent` mein `maxAttempts` terminal stop; `GET /ack` & `/decline` par confirmation form + `POST` mutation; `UsersNear` `IS NOT NULL` filter; `(created_at, id)` cursor pagination.

### 15. `help/` & `feedback/` Swapped `apperr.New` Args, Orphaned Files & `support/queries` Parity
- **Files & Lines:**
  - `internal/help/service/service.go` (L41, L46, L50, L56, L98-L156), `handler/handler.go` (L51-L306), `repository/repository.go` (L44-L80)
  - `internal/feedback/service/service.go` (L43-L207), `handler/handler.go` (L105-L189), `dto/feedback.go` (L17-L25), `repository/repository.go` (L123, L240-L244)
- **Kya Bug Hai:**
  1. **Swapped `apperr.New` Args:** Dono services `apperr.New(status, message, code)` bhejti hain jabki signature `(status, code, message)` hai — JSON responses mein `errorCode` aur `message` ulte aate hain!
  2. **`help`:** `user_name` >100 chars (`CONCAT(first, last)`) -> **500**; `GetByID` `GET` par `READ` mutate karke stale `updatedAt` deta hai; `parseDate` UTC use karta hai; `HELP-02` alias `/api/v1/support/queries` missing hai.
  3. **`feedback`:** Upload `Submit` validation/`409` se pehle run hokar files orphan karta hai; `h.store == nil` file silently drop karta hai; `app_feedback(user_id)` unique index missing (concurrent duplicate feedback race); byte slicing `v[:50]` UTF-8 corrupt karta hai; blank status `""` `200` no-op update karta hai.
- **Expected Result:** `apperr.New(status, code, message)` order fix karein; `user_name` 100 runes clamp karein; validation/duplicate check ke baad upload karein + unique partial index add karein.

### 16. `faq/`, `privacypolicy/`, `contactus/`, `support/`, `admin/` & `scripts/` Fixes
- **Files & Lines:**
  - `internal/faq/sanitizer/sanitizer.go` (L10-L118), `service/service.go` (L101-L178)
  - `internal/privacypolicy/service/service.go` (L41-L187), `repository/repository.go` (L17, L53-L217), `handler/handler.go` (L27-L36)
  - `internal/contactus/service/service.go` (L50-L190), `handler/handler.go` (L82-L89)
  - `internal/support/handler/handler.go` (L38, L146-L257)
  - `internal/admin/handler/handler.go` (L71-L776), `facility.go` (L41-L483), `decisions.go` (L79-L160)
  - `docker-compose.yml`, `dumps/README.md`, `scripts/*`
- **Kya Bug Hai:**
  1. **Stored XSS (`faq` & `privacypolicy`):** `faq/sanitizer.go` `<img/src=x/onerror=...>`, `<svg/onload=...>`, `&#106;avascript:`, aur `data:image/svg+xml` se bypass hota hai; `privacypolicy` raw unsanitized HTML store & serve karta hai!
  2. **`privacypolicy` Race & Empty Lockout:** `VersionExists` aur `Activate` concurrent `23505` par **500** dete hain; `ErrNoActivePolicy` unused hone se last active policy deactivate ho sakti hai (`GET /privacy-policy` -> 404).
  3. **`contactus` & `support`:** `contactus` email >255 chars -> **500** aur TOCTOU status race; `support` update asymmetric check se email aur phone dono blank karne deta hai.
  4. **`admin` (`handler.go` & `facility.go`):** `listUsers`/`listVendors`/`listFacilities` `role`/`status`/`search`/`type` filters ignore ya mis-map karte hain; `clearRating` `PENDING` aur `REJECTED` reviews ko `avg_rating` mein gin leta hai; `blockUser` self-block allow karta hai, audit/notify skip karta hai, aur DB errors ko `404` mask karta hai; `rejectKyc`/`approveFacility` JSON body `reason` ignore karte hain; `patchFacility` length/URL/range validate nahi karta.
  5. **Ops/Scripts:** `docker-compose.yml` ports `0.0.0.0` par bind aur Valkey without password/persistence hai; `dumps/README.md` quarantined AWS key note check karein; Postman generators mein multiple contract mismatches hain.
- **Expected Result:**
  - `faq` aur `privacypolicy` HTML ko parser-based allowlist sanitizer (`bluemonday`) se sanitize karein.
  - `privacypolicy` `23505` ko `409` map kare aur last active policy deactivation block kare.
  - `admin` `clearRating` mein `AND status = 'APPROVED'`, self-block prevention, proper filter wiring, aur `audit.Record` add karein.

---

## Phase 4: Mandatory Backend Edge Test Suite Matrix (`go test ./...`)

1. **`auth`:** Suspended/inactive/deleted user rejected in `Login`, `Refresh`, `VerifyOtp`, `ResendOtp`, `ForgotPassword`, `Me`; `/otp/resend` rejects `PASSWORD_RESET`; `LoginWithGoogle` clears `password_hash` on unverified link + rejects empty `sub`; >72-byte password returns `400` (not `500`); concurrent duplicate register -> `409`; `User-Agent` >500 chars clamped; JWT tampered/non-HS256 `alg` rejected.
2. **`booking` & `quote`:** Hotel hourly package with `days > 1` or non-hourly slot; `base_price_per_day = NULL` rejected (`400`); Quote total === `CreateVenueBooking` total; 2 coupons exceeding 50 chars succeed; `BLOCKED` `FULL_DAY` blocks `MORNING`/`EVENING`; `Decide` with `BK-...` reference ID + paid booking reject refund; `Cancel` blocked for facility owner & completed stays; invalid UUIDs -> `400`.
3. **`payment`:** `HandleWebhook` & `Sync` succeed in Postgres with `25%` (`ROUND((paid_amount+$2)::numeric, 2)`) and transition `PENDING -> CONFIRMED`; concurrent `Create` by non-owner during `singleflight` returns `403`; Cashfree amount/currency mismatch rejected; late webhook on `CANCELLED` booking does not silently corrupt state; `MockPaymentProvider` honors configured webhook secret; `getPolicy` invalid UUID -> `400` & unauthorized -> `403`.
4. **`facility`, `coupon`, `vendors`, `user`, `search`, `recommendation`:** `ROLE_SUPER_ADMIN` accepted across all admin endpoints; image decompression bomb (huge PNG dimensions) rejected before OOM; XSS `.html` disguised as `.png` and `javascript:` URLs rejected; `NaN` coordinates -> `400`; `addFavourite` missing facility -> `404`; `search` hotel price filtering + `DELETE /search/recent/{term}` + revoked JWT ignored; `vendors/properties` `totalElements` matches DB count.
5. **`notification`, `review`, `help`, `feedback`, `faq`, `privacypolicy`, `contactus`, `support`, `admin`:** Chased notification stops at `MaxAttempts` (no infinite loop); `/ack` & `/decline` safe from `GET` link-prefetch; `UsersNear` excludes `NULL` coords; SMTP subject CR/LF stripped; `help`/`feedback` `apperr` JSON fields in right order; `faq`/`privacypolicy` XSS payloads stripped; `admin` `clearRating` only counts `APPROVED` reviews; `support` cannot blank both email and phone.
