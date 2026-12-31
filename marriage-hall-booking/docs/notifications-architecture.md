# Notifications Architecture & Provider Configuration Guide

This service implements a transactional outbox and provider-based multi-channel notification pipeline across **Email**, **SMS**, **WhatsApp**, and **Push Notifications**.

---

## Core Design Principles

1. **Provider-Based Channels:** Each channel (`EMAIL`, `SMS`, `WHATSAPP`, `PUSH`) delegates to an interchangeable vendor provider selected by environment variables (`NOTIFY_<CHANNEL>_PROVIDER`).
2. **Non-Blocking Startup:** Missing vendor credentials log startup warnings and never crash or prevent `cmd/api` or `cmd/worker` from starting.
3. **Truthful Delivery Accounting (Never Misreport Mock/Skipped):**
   - `DELIVERED` / `status = 'SENT'`: Only set when a live provider explicitly accepts the message.
   - `MOCKED` / `status = 'MOCKED'`: Set when `NOTIFY_<CHANNEL>_PROVIDER=mock` or `NOTIFY_MOCK_MODE=true` (development only). `sent_at` stays `NULL`.
   - `SKIPPED` / `status = 'SKIPPED'`: Set when a channel is disabled, missing credentials, opted out by user preferences, or a push user has no active registered devices. `sent_at` stays `NULL`.
   - `FAILED`: Set after `MaxAttempts` vendor errors; intermediate failures stay `PENDING` with scheduled backoff.
4. **Idempotency & Concurrency:** Outbox inserts enforce `UNIQUE (event_type, subject_id, recipient_role, channel)` (`ON CONFLICT DO NOTHING`), and workers claim rows with `FOR UPDATE SKIP LOCKED`.
5. **User Preferences & Device Token Management:** Users can enable/disable channels independently (`GET`/`PUT`/`PATCH /api/v1/notifications/preferences`) and manage FCM push tokens (`GET`/`POST /api/v1/devices`, `DELETE /api/v1/devices/{token}`).

---

## Delivery Tracking Schema & API

Migration `083_notification_delivery_preferences.sql` tracks per-channel delivery telemetry on `notifications`:

- `status`: `PENDING`, `SENT`, `MOCKED`, `SKIPPED`, `ACKED`, `FAILED`, `CANCELLED`, `DECLINED`
- `delivery_status`: `PENDING`, `DELIVERED`, `MOCKED`, `SKIPPED`, `FAILED`
- `provider`: active provider slug (`smtp`, `sendgrid`, `twilio`, `msg91`, `meta_whatsapp`, `twilio_whatsapp`, `fcm`, `mock`, `preference`)
- `external_message_id`: vendor message ID returned by SendGrid (`X-Message-Id`), Twilio (`sid`), MSG91 (`request_id`), Meta (`wamid.*`), or FCM (`projects/.../messages/...`)
- `last_attempted_at`: timestamp of last send attempt

### Notification Endpoints

| Method & Path | Purpose |
|---|---|
| `GET /api/v1/notifications` | Paginated in-app feed (collapsed per event) |
| `GET /api/v1/notifications/unread-count` | Unread badge count |
| `PUT\|PATCH /api/v1/notifications/{id}/read` | Mark single notification read |
| `PUT\|PATCH /api/v1/notifications/read-all` | Mark all read |
| `GET /api/v1/notifications/{id}/deliveries` | Per-channel delivery tracking (`status`, `deliveryStatus`, `provider`, `externalMessageId`, `lastError`) |
| `GET /api/v1/notifications/preferences` | Fetch `{ emailEnabled, smsEnabled, whatsappEnabled, pushEnabled, geoEnabled }` |
| `PUT\|PATCH /api/v1/notifications/preferences` | Partial update of user channel preferences |
| `PUT /api/v1/users/me/location` | Update device/city coordinates for geo radius notifications |
| `PUT /api/v1/users/me/geo-notifications` | Toggle geo-targeted announcements |
| `GET /api/v1/devices` | List registered push devices for current user |
| `POST /api/v1/devices` | Register / reactivate FCM token (`ANDROID` \| `IOS` \| `WEB`) |
| `DELETE /api/v1/devices/{token}` | Unregister device token on logout |

---

## Step-by-Step Provider Configuration

### Development Mode (Mock Providers)

To exercise bookings, outbox retries, and in-app feed locally without external vendor keys:

```env
APP_ENV=development
NOTIFY_MOCK_MODE=true
```

Or enable mock mode per channel:

```env
NOTIFY_EMAIL_PROVIDER=mock
NOTIFY_SMS_PROVIDER=mock
NOTIFY_WHATSAPP_PROVIDER=mock
NOTIFY_PUSH_PROVIDER=mock
```

Every dispatched message logs `[MOCK] simulated delivery`, marks `delivery_status = 'MOCKED'` and `status = 'MOCKED'`, and never reports `SENT` / `DELIVERED`. (`NOTIFY_MOCK_MODE=true` is ignored automatically when `APP_ENV=production`.)

To completely turn off a channel even when credentials exist:

```env
NOTIFY_SMS_ENABLED=false
# or
NOTIFY_SMS_PROVIDER=disabled
```

---

### 1. Email Providers

#### Option A: SMTP (`NOTIFY_EMAIL_PROVIDER=smtp`)
1. Obtain SMTP credentials (e.g., AWS SES SMTP, Zoho, Postmark, or Gmail App Password).
2. Set in `.env`:
   ```env
   NOTIFY_EMAIL_ENABLED=true
   NOTIFY_EMAIL_PROVIDER=smtp
   SMTP_HOST=smtp.example.com
   SMTP_PORT=587
   SMTP_USER=apikey
   SMTP_PASS=your_smtp_password
   SMTP_FROM=no-reply@apnavenues.com
   ```

#### Option B: SendGrid v3 API (`NOTIFY_EMAIL_PROVIDER=sendgrid`)
1. Create a Mail Send API key in SendGrid and verify your sender identity/domain.
2. Set in `.env`:
   ```env
   NOTIFY_EMAIL_ENABLED=true
   NOTIFY_EMAIL_PROVIDER=sendgrid
   SENDGRID_API_KEY=SG.xxxxxx
   SENDGRID_FROM=no-reply@apnavenues.com
   ```

---

### 2. SMS Providers

#### Option A: Twilio SMS (`NOTIFY_SMS_PROVIDER=twilio`)
1. Copy Account SID and Auth Token from Twilio Console, plus an SMS-capable Twilio number (`+1...` or DLT-registered Indian sender ID).
2. Set in `.env`:
   ```env
   NOTIFY_SMS_ENABLED=true
   NOTIFY_SMS_PROVIDER=twilio
   TWILIO_SID=ACxxxxxxxxxxxxxxxx
   TWILIO_TOKEN=your_auth_token
   TWILIO_FROM=+15550001234
   ```

#### Option B: MSG91 Flow API (`NOTIFY_SMS_PROVIDER=msg91`)
1. Register your DLT Entity ID, Header (`sender_id`), and SMS Flow Template ID in MSG91.
2. Set in `.env`:
   ```env
   NOTIFY_SMS_ENABLED=true
   NOTIFY_SMS_PROVIDER=msg91
   MSG91_AUTH_KEY=your_msg91_authkey
   MSG91_SENDER_ID=APNAVN
   MSG91_TEMPLATE_ID=your_dlt_template_id
   ```

---

### 3. WhatsApp Providers

#### Option A: Meta WhatsApp Cloud API (`NOTIFY_WHATSAPP_PROVIDER=meta`)
1. In Meta for Developers → WhatsApp → API Setup, copy your **Phone Number ID** and a permanent **System User Access Token**.
2. Create and approve a utility template (e.g., `booking_alert`) so notifications reach recipients outside the 24-hour customer service window.
3. Set in `.env`:
   ```env
   NOTIFY_WHATSAPP_ENABLED=true
   NOTIFY_WHATSAPP_PROVIDER=meta
   WHATSAPP_PHONE_ID=123456789012345
   WHATSAPP_TOKEN=EAAGxxxxxx
   WHATSAPP_TEMPLATE=booking_alert
   WHATSAPP_LANG=en_US
   ```

#### Option B: Twilio WhatsApp (`NOTIFY_WHATSAPP_PROVIDER=twilio`)
1. Enable a WhatsApp-approved Twilio sender in Twilio Console.
2. Set in `.env`:
   ```env
   NOTIFY_WHATSAPP_ENABLED=true
   NOTIFY_WHATSAPP_PROVIDER=twilio
   TWILIO_SID=ACxxxxxxxxxxxxxxxx
   TWILIO_TOKEN=your_auth_token
   TWILIO_WHATSAPP_FROM=whatsapp:+14155238886
   ```

---

### 4. Push Notifications (`NOTIFY_PUSH_PROVIDER=fcm`)

1. Open **Firebase Console → Project settings → Service accounts** and generate a private key JSON file.
2. Store the JSON file securely outside Git (e.g., `/etc/apnavenues/firebase-service-account.json` with `chmod 600`).
3. Set in `.env`:
   ```env
   NOTIFY_PUSH_ENABLED=true
   NOTIFY_PUSH_PROVIDER=fcm
   FCM_PROJECT_ID=your-firebase-project-id
   FCM_CREDENTIALS_FILE=/etc/apnavenues/firebase-service-account.json
   ```
4. For the mobile client (`hall`), place `google-services.json` in `android/app/` (and `GoogleService-Info.plist` for iOS) so devices obtain FCM tokens and register via `POST /api/v1/devices`. Dead tokens (`404 UNREGISTERED` / `400 INVALID_ARGUMENT`) are automatically deactivated.
