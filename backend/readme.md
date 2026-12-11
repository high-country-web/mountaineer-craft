# Backend configuration

Copy `example.env` to `.env` and configure the existing Redis and Discord settings.

## Diagnosing Discord rate limits

Membership checks share a successful result in Redis for 30 seconds, scoped to
the required guild and a hash of the OAuth token. Concurrent checks in one
backend process share a single Discord request, including its retry. The cache
is bounded by its Redis TTL and is never used after expiry or on a cache error.
Sessions and admin/payment permissions are still checked on each request.
Leaving Discord can take up to 30 seconds to affect website access. Non-members
and failed checks are not cached, so the manual join check can succeed immediately.

After deploying the backend, filter its logs for `Discord API rate limited`.
Each 429 logs the Discord route, retry delay in seconds, scope (`user`, `global`,
or `shared` when supplied), global flag, bucket, limit/remaining counts, reset
delay, Discord error code, Cloudflare ray ID, and response format. Missing
headers appear as empty strings. The attempt number and `retry` flag show
whether the backend will make its single short retry. The final membership
failure also includes the website API route that triggered the check.

Only selected bounded metadata is logged; credentials and raw response bodies
are excluded. `json_body=false` with an HTML content type can help distinguish
an edge/proxy response from Discord's normal JSON limit response. A 429 alone
does not establish which rate limit was exceeded. See
[Discord rate limits](https://github.com/discord/discord-api-docs/blob/main/developers/topics/rate-limits.mdx).

## Saved website accounts and Discord joining

The existing Redis database also stores non-expiring `website:users:v1:*`
records: Discord ID/name, first and last sign-in, login count, and the last
verified Minecraft UUID/check time. OAuth tokens remain in separate expiring
sessions. `GET /admin/users?page=0` lists 50 users at a time, ordered by latest
login, behind the existing session, live membership, and admin guards. The
dashboard begins recording users on their next successful login after deployment;
it cannot reconstruct old expired sessions. The list is login history, not a
live online-user list.

Verified DiscordSRV link snapshots are stored in Redis under
`website:minecraft-links:v1:*`, scoped to their configured source. Returning
users reuse that snapshot across sessions and backend restarts. Linked accounts
revalidate within five minutes; missing links revalidate after 30 seconds. An
expired snapshot must be refreshed successfully before returning a link. Discord
membership and purchase entitlements are still checked independently. Redis AOF
and `redis-data` preserve accounts across redeploys; back up that volume and do
not delete it. Redis should use `maxmemory-policy noeviction`.

Website OAuth now requests `guilds.join` along with identity, email, and guild
access. To enable automatic joining on login, set `DISCORD_OAUTH_BOT_TOKEN` on
the backend to the **bot token from the website's `DISCORD_CLIENT_ID`
application**. The helper bot belongs to a separate application in the example
configuration, so its token cannot be substituted. Invite the OAuth application's
bot to `DISCORD_REQUIRED_GUILD_ID` with **Create Instant Invite** permission.
Discord displays consent for the join scope. Only users who consented and are
not already members are added. Join failures retain the manual invite flow.
Membership screening remains in Discord; joining does not bypass it. See
[Discord Add Guild Member](https://github.com/discord/discord-api-docs/blob/main/developers/resources/guild.mdx#add-guild-member).

## Stripe payments and donations

The public website `/support` page offers a $5 USD one-time download unlock and
separate custom donations ($1–$1,000 USD), either once or monthly. Checkout and
billing management require the existing Discord sign-in and live guild membership.
Donations never grant world access. Monthly donations use Stripe subscriptions;
customers can manage/cancel them using **Manage billing & monthly donations**.

Sandbox billing is additionally restricted to `ADMIN_DISCORD_IDS`, including
checkout, purchase history/verification, and the portal. This is enforced on the
backend. With test credentials on the production deployment, visitors and ordinary
members see payments as coming soon; only the designated administrator sees test
checkout. Public Stripe configuration contains no credentials, and webhooks remain
accessible to Stripe with signature verification. Switching to live credentials
opens donations to signed-in members; download purchases remain blocked until ZIP
delivery exists. A separate staging deployment is optional for this workflow.

Configure these variables on the Go backend only (also passed by Compose):

```dotenv
STRIPE_SECRET_KEY=your-sandbox-server-key
STRIPE_WEBHOOK_SECRET=your-webhook-signing-secret
STRIPE_DOWNLOAD_PRICE_ID=price_1UipSwJr4wddiVNXfMVp3FWg
STRIPE_DONATION_PRICE_ID=price_1UipUSJr4wddiVNX8WEkp9BP
WEBSITE_URL=https://mountaineercraft.net
```

For local development set `WEBSITE_URL=http://localhost:3000`. Both prices must
be active USD one-time prices from the same Stripe account/mode as the key. The
download price must be exactly 500 cents. The donation price identifies the
donation product; Checkout uses an inline price for the chosen amount, including
a recurring monthly inline price when requested. Never expose server keys through
`NEXT_PUBLIC_` variables. Start in a Stripe sandbox, then use the corresponding
live credentials and prices only when ready for real donations. The supplied
live IDs are `price_1UipNfJa3REsUoC3FhULPvJ9` (downloads) and
`price_1Ui6nTJa3REsUoC32CBJYhgM` (donations).

### Webhook and billing portal setup

After deploying the backend, create a **snapshot** webhook destination in Stripe
Workbench for **Your account**, pointing to:

```text
https://api.mountaineercraft.net/billing/webhook
```

Select `checkout.session.completed`, `checkout.session.async_payment_succeeded`,
`charge.refunded`, and `charge.dispute.created`. Put that endpoint's `whsec_...`
signing secret in `STRIPE_WEBHOOK_SECRET`, then restart/redeploy the backend.
Checkout stays disabled until both keys and both price IDs are configured.
For local testing, `stripe listen --forward-to localhost:4002/billing/webhook`
provides a separate local signing secret. Use that instead of a Dashboard
endpoint's signing secret when forwarding through the CLI.

Enable Stripe's hosted **Customer portal** in each mode and allow subscription
cancellation and payment-method updates. The backend uses the default portal
configuration; no portal configuration ID is needed. A restricted API key needs
the permissions for reading/creating Prices, creating Customers and Checkout Sessions,
reading Checkout Sessions/PaymentIntents, and creating Billing Portal Sessions.
Configure these permissions against Stripe's current resource names and verify
in sandbox before using a restricted live key.

### Verification, persistence, and world downloads

The public `GET /billing/config` publishes feature flags only. The member-only
routes are `POST /billing/checkout`, `GET /billing/account`, `GET /billing/status`,
`GET /billing/downloads`, `POST /billing/download`, and `POST /billing/portal`.
Their website proxies are `/api/billing/{action}`.
The download endpoint rechecks purchase access, validates the archive key, and
returns a 15-minute private R2 download URL. See
[manual world ZIP setup](../deploy/WORLD-DOWNLOADS.md) for administrator-triggered publishing.
Browser POSTs require a matching Origin. Checkout amounts, product selection,
Discord ownership, success/cancel destinations, and customer identity are set or
validated by the backend. Checkout creation is rate-limited per user and uses
Stripe idempotency keys. No client-supplied price or customer ID is accepted.

The webhook verifies Stripe signatures and timestamps using Stripe's official
Go SDK. Fulfillment retrieves the actual Checkout Session and verifies its
mode, ownership, application metadata, paid status, amount, currency, quantity,
and download price. A success-page URL by itself never grants access. Only the
owner can inspect a checkout. The return page retries pending verification and
uses the same idempotent fulfillment as the webhook. Full refunds and opened
disputes revoke that purchase's access; a replay cannot reinstate it. Partial
refunds do not revoke access. Reinstatement after a won dispute is not automated.

Payment records, Stripe customer IDs, and per-purchase download entitlements use
non-expiring `billing:v1:test:*` and `billing:v1:live:*` Redis keys, independently
of expiring Discord sessions. Existing Compose Redis AOF and its persistent
volume retain these records across redeploys. Keep Redis non-evicting and back up
this volume: deleting it loses local purchase/customer mappings. Stripe remains
the external payment record, but automatic recovery from Stripe after volume loss
is not implemented. Test and live keys must never share entitlements.

After a verified world-download payment, `/support` redirects to `/me/downloads`.
The library is also linked from the profile and the support page for returning
purchasers. Donations do not redirect to the library or grant download access.
Library listing rechecks membership, sandbox permissions, and the purchase
entitlement; refunded/disputed purchases are denied.

Configure private Cloudflare R2 storage on the backend (Compose passes these
settings through):

```dotenv
R2_ACCOUNT_ID=your_32_character_cloudflare_account_id
R2_WORLD_BUCKET=mountaineer-worlds
R2_WORLD_PREFIX=worlds/
R2_ACCESS_KEY_ID=your_r2_s3_access_key_id
R2_SECRET_ACCESS_KEY=your_r2_s3_secret_access_key
```

Use an R2 S3 credential with Object Read access restricted to this bucket. Keep
the bucket private, without public `r2.dev` or custom-domain access. The optional
prefix limits the library to that folder; an empty prefix lists the whole bucket.
Publish only intended customer archives in that location. Only nonempty `.zip`
objects appear. Size and last-modified time come directly from R2; replacing a
ZIP updates its displayed details on the next refresh. Folder names distinguish
archives with the same filename. Listing is bounded to 10 S3 pages and fails
instead of silently returning an incomplete library if that limit is exceeded.

The library shows metadata and a Download ZIP button. `POST /billing/download`
requires the same membership and purchase checks as listing, confirms the object
exists, and issues a signed attachment URL valid for 15 minutes. Files are
downloaded directly from R2 rather than streamed through the website backend.
Missing R2 configuration shows a saved-access empty state; an R2 error shows a
retry state. See [Cloudflare's Go SDK example](https://developers.cloudflare.com/r2/examples/aws/aws-sdk-go/).

Sandbox download checkout remains available to administrators. **Live download
checkout remains blocked in the backend** until delivery is verified and explicitly enabled for launch;
real donations can be enabled independently. No real payment was made during development.

## Admin storage overview

`/admin` on the website requires Discord sign-in, current server membership, and
an exact Discord user ID in the Go backend's comma-separated `ADMIN_DISCORD_IDS`.
Set `ADMIN_DISCORD_IDS=338192747754160138` for the designated administrator.
An empty allowlist denies everyone. The backend enforces these checks on
`/admin/users`, `/admin/world-backup`, and the storage routes; hiding the navigation link
is not the access control. The frontend forwards only its HttpOnly session token.

The `/admin` overview shows server state, uptime, CPU, memory, disk, and network
totals, refreshed every 30 seconds. Shared navigation links to `/admin/users`,
`/admin/world-downloads`, and `/admin/storage`. Selecting a user opens
`/admin/users/:id` with stored sign-in and Minecraft-link details; the backend's
`GET /admin/users/:id` uses the same admin guards as the directory and returns
404 for an unknown user. All admin pages enforce access before rendering and
preserve their destination when redirecting to sign in.

The storage page shows Panel resource totals and a manually started background
scan of Pterodactyl file-list metadata. The Client API key needs `file.read`
(list directories), in addition to the existing resource permissions. Scans never
read file contents, follow symlinks, delete files, or invoke shell commands. No
Minecraft management API connection or host terminal is required.

One scan can run per backend process, with one directory request per second,
45-second upstream timeouts, 32 MiB listing limits, a 20-minute/2,000-directory
budget, and a five-minute cooldown after completion. Results are held in memory
and reset on backend restart. Run a single backend replica to share the scan and
cooldown across administrators. Polling reads progress, not a new directory scan.

Categories separate the Overworld, Nether, End, other world data, Pl3xMap tiles,
plugins/databases, logs, local backups, software/caches, and other files. Both
modern `world/dimensions/minecraft/*` and older default world layouts are handled.
Custom world directories are grouped under other files. Failed requests, links,
rate limiting, or limits produce a clearly marked partial scan with lower bounds.
Large directories that the Panel cannot list still require host-side disk tools
for a complete measurement. This is not an atomic snapshot: file sizes can differ
from Panel disk usage because of allocation, cached totals, and concurrent writes.
Backups outside the server filesystem are not included.

Deploy the frontend and backend together. In Coolify set `ADMIN_DISCORD_IDS` on
the Compose resource and redeploy; it is passed only to the backend. No new
frontend secrets are needed. The **Admin** navigation link appears after the
authorized user signs in or their session check refreshes.

## Public server activity

`GET /status` returns only `players_online` (an integer) and `updated_at` (UTC ISO timestamp). The homepage calls this through the public Next.js `/api/server/status` route. No login or Discord membership is required to view it.

Configure these variables on the Go server:

```dotenv
PLAN_API_URL=https://analytics.mountaineercraft.net
PLAN_API_USERNAME=apiuser
PLAN_API_PASSWORD=your-password
PLAN_SERVER_ID=
```

Keep the password on the Go server. Do not use a `NEXT_PUBLIC_` variable. The Plan account needs access to `/v1/datapoint?type=PLAYERS_ONLINE`. `PLAN_SERVER_ID` optionally selects one server; leave empty for Plan's default scope (which may be the whole network).

If Plan rejects that default scope with HTTP 400 and `PLAN_SERVER_ID` is blank,
the backend reads `/v1/networkMetadata` and retries with the server UUID only
when exactly one valid server is returned. Give the Plan account access to that
endpoint for this fallback. Multiple servers require an explicit `PLAN_SERVER_ID`;
the backend never chooses an arbitrary server. A working default/network count
is unchanged. If an explicit server still returns 400, check the installed Plan
instance's `/docs` for the supported metric and filters. Discovery and request
errors remain subject to the existing 30-second failure backoff.

Plan uses form login at `POST /auth/login` with `user` and `password`, followed by the returned `auth` cookie. The backend keeps that cookie in memory, renews it once on authentication failure, caches counts for 15 seconds, and backs off for 30 seconds after a failure. The browser refreshes every 30 seconds. Missing credentials or invalid/unavailable upstream data return a generic HTTP 503 without publishing Plan's response.

Plan's `/v1/datapoint` returns an object such as `{"type":"PLAYERS_ONLINE","value":7,"formatType":"NONE","timestamp":1792195200000}`. The backend validates the metric type and reads the nonnegative integer from `value`; it does not expect a bare JSON number or forward Plan's metadata.

A count of zero means no players online; it does not establish that the Minecraft server is offline. This display reports player activity, not a separate Minecraft reachability probe. `/v1/playersTable` contains historical players and must not be used as an online player count.

Status failures are logged to the Go backend console (stderr) as `[ERROR] GET /status` with the failed operation and reason, including upstream HTTP codes, missing `PLAN_API_PASSWORD`, timeouts, and invalid response formats. Each failed refresh logs once; requests served during the 30-second failure backoff do not repeat the log. Credentials, cookies, upstream bodies, and configured URLs are omitted. The public JSON remains generic. The Next.js server console also logs backend HTTP failures, invalid payloads, and connection failures for `/api/server/status`; a backend HTTP 503 should be investigated in the Go console for the Plan-specific cause.

## Public server resource stats

`GET /stats` returns an allowlisted resource snapshot for the Minecraft server.
The website's public `/stats` page calls it through `/api/server/stats`. It uses
the same `PTERODACTYL_PANEL_URL`, `PTERODACTYL_MINECRAFT_SERVER_ID`, and
`PTERODACTYL_CLIENT_API_KEY` settings as account linking. The Client API user needs
access to this Minecraft server. File-read permission is only needed for account
links, not resource stats. No extra frontend credentials or mounts are required.

The backend calls Pterodactyl's
[`GET /api/client/servers/{server}/resources`](https://docs.pterodactyl.io/v1/api/client-server/get-resource-usage).
Only state, current uptime in milliseconds, memory bytes, CPU percent, disk bytes,
received/sent byte counters, and the retrieval timestamp are published. Raw Panel
responses, credentials, configuration, and server identifiers are not forwarded.
CPU can exceed 100%: 100% represents one core. Missing readings remain null and
display as unavailable; they are not replaced with zeroes. A stopped server is a
successful offline reading, distinct from a Panel connection failure. Uptime is
time since this start, not a historical availability percentage.

Requests share a 15-second backend cache and an 8-second upstream timeout.
Failures back off for 30 seconds and return a generic 503. Error logs contain
sanitized failure reasons and HTTP codes without Panel URLs, keys, or bodies.
The browser refreshes every 30 seconds while visible and retries on tab focus.
Pterodactyl itself may cache readings, so this is periodic monitoring rather than
instantaneous telemetry. On failed refreshes, the page labels its last successful
readings as old and shows a retry notice.

Network totals are cumulative counters. Average transfer rates use changes in
counters divided by reported uptime changes between consecutive running samples;
they remain unavailable before two samples or when counters/uptime reset. Memory
and CPU charts retain at most 30 samples in the open tab, with no persistent
history. Deploy both frontend and backend and restart the backend after setting
the Panel variables. The existing Plan-powered `/status` player count is separate.

## Public player directory

`GET /players` returns `{ "players": [...] }`; `GET /players/:slug` returns one
profile, where the slug is a Minecraft UUID. Both routes are public. They reuse
the `PLAN_API_*` settings above and optional `PLAN_SERVER_ID`. The Plan account
also needs access to `/v1/playersTable` and `/v1/player` (player overview).
The directory expects Plan's structured `players` array (`playerUUID`,
`playerName`, `playtimeActive`, `sessionCount`, `registered`, `lastSeen`).
See [Plan's player DTO](https://github.com/plan-player-analytics/Plan/blob/master/Plan/common/src/main/java/com/djrapitops/plan/delivery/domain/datatransfer/TablePlayerDto.java).

Only names, UUIDs, activity dates, active playtime, session counts, online status,
deaths, and kill counts are published. Connection data, location, extensions,
account links, and Plan cookies are never forwarded. Directory refreshes and
failure retries are limited to once every 30 seconds. Profile requests are limited
to players in the configured directory. Unknown UUIDs return 404 and upstream
failures return a generic 503. Missing metrics remain null rather than fabricated
zeroes. An empty directory is a successful empty array.

Profile death and kill counts accept both Plan's legacy snake_case fields
(`death_count`, `mob_kill_count`, `player_kill_count`) and newer camelCase fields
(`deathCount`, `mobKillCount`, `playerKillCount`) inside `info`. The Plan account
needs player overview permission for these fields; missing or invalid values
remain unavailable.

## Discord account links

The member-only `GET /me/minecraft` endpoint reads the signed-in user's immutable
Discord ID from their authenticated session and looks it up in DiscordSRV's live
`accounts.aof` file, fetched through the Pterodactyl Client API or read locally.
The frontend proxies this through `/api/account/minecraft`
using the HttpOnly session cookie. Discord membership is still enforced on every
request. Plan supplies public stats only; usernames are never used to verify links.

### Pterodactyl Client API (no mounts)

Set these in the Go backend's `.env` (never frontend variables):

```dotenv
PTERODACTYL_PANEL_URL=https://panel.example.com
PTERODACTYL_MINECRAFT_SERVER_ID=abcd1234
PTERODACTYL_CLIENT_API_KEY=your-client-api-key
```

Use the short 8-character ID from the Minecraft server's Panel URL:
`https://panel.example.com/server/abcd1234`. Generate a **Client API key** from
Account → API Credentials (`/account/api`), not an Application API key from the
admin area. For limited access, create a dedicated Panel user, add it as a subuser
of the Minecraft server with `file.read-content` permission, and generate the key
while signed in as that user. This permission allows reading server files, not
just `accounts.aof`; Pterodactyl does not scope it to one path.

The backend requests:

```text
GET /api/client/servers/abcd1234/files/contents?file=%2Fplugins%2FDiscordSRV%2Faccounts.aof
Authorization: Bearer <client-api-key>
```

The file path is relative to the Minecraft server's root; do not include
`/home/container`. The backend fetches the current file on each account lookup,
then replays its link/unlink records. There is no background polling or stale
link cache. HTTPS is required, redirects are refused, and requests time out after
five seconds. Permission errors, rate limits, network failures, or invalid file
data return a generic 503; retry with **Check again** after resolving the issue.
No account mappings or Panel credentials are sent to the browser.

Setting any of these three variables selects API mode. Supply all three; partial
configuration fails closed. API mode takes precedence over the local file option.
Restart the backend after configuring it. No Wings changes or mounts are needed.

See [Pterodactyl file contents API](https://docs.pterodactyl.io/v1/api/client-server-file-manager/get-get-file-contents)
and [API authentication](https://docs.pterodactyl.io/v1/api).

### Alternative: local file or read-only mount

Leave all three Panel API settings empty and set this in the Go backend's `.env`:

```dotenv
DISCORDSRV_ACCOUNTS_FILE=/home/container/plugins/DiscordSRV/accounts.aof
```

This path must exist **inside the backend's filesystem**. A path visible in the
Minecraft container is not automatically visible in the API container. If they
run separately, mount the live DiscordSRV directory read-only into the backend
and use its mounted path, for example:

```yaml
volumes:
  - /actual/host/path/to/plugins/DiscordSRV:/mnt/discordsrv:ro
environment:
  DISCORDSRV_ACCOUNTS_FILE: /mnt/discordsrv/accounts.aof
```

Replace the host path with the real directory on the Docker host; the Minecraft
container's `/home/container` path may have a different host location. Mount the
**directory**, since DiscordSRV replaces `accounts.aof` when compacting it. Give
the API process read permission. Do not serve this directory publicly or upload
account mappings to the frontend. If the API runs on another machine, it needs
a live shared mount; copying this file once will leave unlink/relink data stale.
Restart the Go backend after configuring the path.

When refreshing the saved snapshot, the reader replays link and removal records,
including removals by Discord ID, UUID, or both. It never modifies DiscordSRV's files and does not
fall back to username guesses or an expired snapshot when reading fails. Missing,
malformed, conflicting, oversized (over 16 MiB), or incomplete files return a
generic 503. A brief 503 during DiscordSRV compaction can be retried. Empty files
mean no linked accounts. Missing configuration returns `not_configured`.

A verified link returns `{ "status": "linked", "uuid": "...", "player": ... }`.
If Plan is unavailable or has no public record yet, `player` is null and the
verified UUID still appears. An absent mapping returns `not_linked`. Account
links never grant permissions or replace the live Discord membership check.
The old `PLAN_DB_*` username-lookup settings are no longer used.

The bot's `/link` command sends a private button to `https://mountaineercraft.net/me`.
Users sign in with the same Discord account they verified in Minecraft; existing
links appear automatically, with no second verification code. Users without an
existing link follow the server's Minecraft-to-Discord code process first.
Deploy the backend, frontend, and bot together; restart the bot to register `/link`.

## World download update requests

Backups and recursive admin storage scans run in the separate [Go worker](cmd/worker/README.md).
The authenticated API forwards admin starts/status requests to `WORKER_CONTROL_URL`
using `WORLD_BACKUP_CONTROL_TOKEN`. The API no longer runs scan goroutines and
the Discord bot no longer runs backup jobs. Deploy the worker alongside the API.
`GET /me?include=minecraft` bundles the Minecraft link/player profile into the
verified Discord session response for the profile page. Lookup failures leave
Discord membership intact and return `minecraft.status=unavailable`.

`GET/POST /me/world-backup-request` let signed-in Discord members request a new
world download. The POST sends a notification through the helper bot to
`WORLD_BACKUP_REQUEST_CHANNEL_ID`, defaulted by Compose to `1579739640573984858`.
Compose maps its existing `DISCORD_TOKEN` to the backend's
`WORLD_BACKUP_REQUEST_BOT_TOKEN`; outside Compose supply that token explicitly.
The bot must be able to view the channel and send messages. Notifications mention
configured admins and identify the requester. Requests never start a backup and
do not require or grant a download purchase. Cooldowns in Redis survive redeploys:
one successful request per member per day, with a shared 15-minute notification
cooldown. See [setup and recovery](../deploy/WORLD-DOWNLOADS.md).
