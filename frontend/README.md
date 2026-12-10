## Cloudflare Workers / OpenNext

The OpenNext setup is already included; you do not need to run `migrate` again.
Run commands from `frontend/`, where this app's `package.json` lives. Use Node.js
22 or newer (Node 24 is recommended). OpenNext 1.20.12 requires Next.js 16.4.1
or newer; this project uses Next.js 16.4.2 and the matching Next.js packages.

```powershell
cd frontend
npm install
npm run preview
```

- `npm run dev`: normal Next.js development server.
- `npm run build:cloudflare`: build the Cloudflare Worker without deploying.
- `npm run preview`: build and run locally in the Workers runtime.
- `npm run deploy`: build and publish the Worker to your Cloudflare account.
- `npm run cf-typegen`: generate Cloudflare binding types.

`wrangler.jsonc` defines the Worker and non-secret production settings. The Go
API stays separately hosted; its Discord client secret, JWT secret, and Redis
credentials belong on the API server, not in the Worker configuration. Confirm
the Discord redirect URL and API origin before deployment. This setup does not
provision an R2 bucket or require ISR caching.

For local Worker development, copy `.dev.vars.example` to `.dev.vars` and use
Next.js `.env.local` files for local application settings. Keep those files out
of Git. OpenNext's Windows support is limited; use WSL or Linux CI if native
Windows build/preview tools fail.

The account gate uses Edge-compatible `src/middleware.ts`, because OpenNext's
Node middleware/`proxy.ts` support is experimental. Next.js 16 prints a middleware
deprecation notice; keep this convention until supported Node middleware is
available in OpenNext. Public browsing and account protection are unchanged.

## Support, payments, and world downloads

`/support` is public and links from the navigation/footer. Checkout and billing
management require Discord sign-in and guild membership. The Go backend handles
Stripe; the frontend needs no Stripe secret or publishable key for hosted
Checkout. Configure backend prices, the server key, webhook signing secret, and
the Stripe Customer portal as described in the backend README. Deploy frontend
and backend together. Sandbox mode is visibly labeled; a Checkout return is
verified server-side before displaying payment confirmation.

Sandbox payment actions are admin-only, enforced by the backend allowlist.
Ordinary visitors see a coming-soon state when test credentials are deployed;
only administrators see sandbox checkout. This allows testing on the production
URL while public payments remain closed.

Donations accept custom USD amounts once or monthly. Download purchases and
donations are separate. Verified download payments redirect to `/me/downloads`,
also accessible through the profile and support page. The purchased library shows
R2 ZIP filenames, folders, sizes, and last-updated dates, newest first. Download
buttons are disabled with a coming-soon label; no download URLs are generated.
Configure the private R2 bucket and
S3 credentials on the backend as described in its README. Empty and unavailable
libraries have explicit states. Live download purchases remain blocked while
administrators can use sandbox checkout.

## Authentication and Discord membership

The `/admin` section includes saved website users, manual world-download creation,
and an administrator-only storage overview. Authorized
users see an **Admin** navigation link. Set `ADMIN_DISCORD_IDS` on the Go backend
(the designated ID is `338192747754160138`), then deploy both services. The page
shows disk usage, background scan progress, and file-size categories; partial
scans are explicitly labeled. See the backend README for Panel permissions,
scan limits, and configuration. The website needs no Panel or management secret.
User records survive logout and redeploys in the existing Redis database; the
list begins recording sign-ins after deployment. Minecraft links reuse a saved
DiscordSRV snapshot, rechecked within five minutes (30 seconds for missing links).
The world-download button shows progress and confirms the 15-minute restart
countdown before starting. See `deploy/WORLD-DOWNLOADS.md` for its shared backend/bot secret.

Discord OAuth requests `guilds.join` consent. With `DISCORD_OAUTH_BOT_TOKEN` set
on the backend, non-members can be added during login; otherwise the manual
invite flow remains available. The token must belong to the website OAuth
application's bot, which needs Create Instant Invite permission in the server.

The homepage, wiki, FAQ, and server-resource links are public and work without
login or Discord membership. Only `/me` and its subpages require a signed-in
Discord server member. The shared Chakra UI navbar and footer are used throughout.
The Go API is retained.

Deploy the frontend and API together. Existing browser-storage JWTs are no
longer accepted; users must sign in again. The frontend now needs a Next.js
server (`npm run build`, then `npm start`), not static-only hosting.

Frontend server environment variables:

- `API_BASE_URL`: Go API origin; defaults to `https://api.mountaineercraft.net`.
- `DISCORD_CLIENT_ID`: defaults to the existing Mountaineer Craft application ID.
- `DISCORD_REDIRECT_URI`: defaults to
  `https://mountaineercraft.net/oauth/discord`. It must match the API setting
  and an allowed redirect URI in the Discord application. For local development,
  configure both servers and Discord for `http://localhost:3000/oauth/discord`.

These settings stay on the server; do not prefix them with `NEXT_PUBLIC_`.
The API requires its existing Discord client credentials, a nonempty
`DISCORD_REQUIRED_GUILD_ID`, `JWT_SECRET`, and a working private Redis connection.
Do not expose Redis publicly: it now holds OAuth access tokens until the web
session expires, at most 24 hours.

OAuth state is verified server-side. The website stores only its session token
in an HttpOnly, SameSite cookie (Secure in production). Discord tokens and user
details remain in Redis. `/me` requires an unexpired session and a Discord
membership check verified within the last 30 seconds. Concurrent requests share
the check; successful results are cached briefly in Redis. Leaving Discord can
take up to 30 seconds to affect access. Non-members receive HTTP 403 without profile data. Missing or
expired sessions receive 401; unavailable membership checks receive 503.
Every future private API group must use both `RequireSession()` and
`RequireDiscordMember()` middleware.

Next.js `src/middleware.ts` protects account HTML and Next.js account-data requests.
`requiresMembership()` in `src/lib/auth.ts` defines protected account routes;
add future private page roots there. The shared client gate also checks on
navigation, tab focus, and once per minute while visible. Public pages render
immediately, even if optional session checks fail or the API is unavailable.
The login/OAuth, Discord join, logout, and temporary error pages are accessible
without membership. The Discord invite opens separately; “I’ve joined — check
again” verifies current membership without repeating OAuth. Leaving the server
removes access at the next check. Signing out revokes the Redis session.

The navbar retains the last verified identity during navigation, rechecks, and
temporary service failures. This does not grant account access: the member gate
still requires a successful check for the current page. A 401, 403, or explicit
logout clears that identity. Protected navigation links use Next.js navigation
with viewport prefetch disabled. Background focus/timer checks keep a verified
page mounted so its widgets retain state and do not repeat their initial loads.
Focus checks within 30 seconds of a successful check are skipped, and
focus/timer events do not overlap an active client check. New protected routes
still wait for their own check, and backend API authorization remains enforced.
On `/me`, that same session check requests `include=minecraft` and returns the
verified Minecraft link and player data with the Discord identity. Both cards
render together; mounting the Minecraft card makes no additional request.
Its **Check again** button still explicitly refreshes `/api/account/minecraft`.
A Minecraft lookup failure returns an unavailable card without invalidating the
Discord session. Other pages keep the lightweight session response.
The backend retries
a Discord 429 once when its retry delay is at most three seconds, within a total
ten-second request deadline. Longer limits and provider outages still fail closed
without deleting the browser session. Backend logs distinguish membership-check
failures from session-store failures.

Membership uses Discord’s existing `guilds` OAuth scope and
[Get Current User Guilds](https://discord.com/developers/docs/resources/user#get-current-user-guilds).
No bot token or additional scope is required.

## Players

The public `/players` directory lists all players recorded by Plan, with Minecraft
skins, name search, and links to `/players/[slug]`. The slug is the Minecraft UUID,
so profile links survive name changes. Profiles show join and last-seen dates,
active playtime, sessions, online status, deaths, and kill counts when available.
Skins use [Crafthead](https://crafthead.net/) with an unavailable-image fallback.

The Next.js server reads the Go API's `/players` and `/players/:slug` routes using
`API_BASE_URL`. Deploy both projects for this feature. Plan credentials remain on
the Go server; no new frontend secrets are needed. An unavailable backend renders
a retry page with HTTP 503; unknown profiles return 404.

## Wiki

The build bundles Markdown files from the repository's `wiki/` folder for the
server, so Workers do not need access to a local filesystem. For example,
`wiki/getting-started.md` is served at
`/wiki/getting-started`, and `wiki/guides/grief-prevention.md` is served at
`/wiki/guides/grief-prevention`. New `.md` files automatically appear in the wiki
index and navigation. The `prebuild` and `predev` hooks generate the bundle
automatically. While a dev server is running, use `npm run wiki:generate` after
editing Markdown. Deploy updated articles with the website. Wiki article
pages and their Next.js data responses are available to everyone.

Optional YAML front matter supplies a `title` and `description`. Without a title,
the filename is used. Relative links to other Markdown files are converted to
wiki URLs. Empty articles remain accessible and are marked as coming soon;
their contents are never filled in automatically.

```md
---
title: Getting Started
description: First steps on Mountaineer Craft
---

# Getting Started

Your article content goes here.
```

## Thoughts

- allow users to login with their discord account on the website and let them get some stats and other stuff
- if a user is logged in then they can view players that are currently online and in game (cool feature)
- https://www.minecartrapidtransit.net/commands/
-
