# Mountaineer Helper

Copy `example.env` to `.env`, configure the Discord and Plan credentials, and install
the dependencies in this directory. `PLAN_API_URL` must be the Plan origin
(for example, `https://analytics.mountaineercraft.net`), not its login or player page.

Use `PLAN_API_URL`, `PLAN_API_USERNAME`, and `PLAN_API_PASSWORD` both locally and
in Coolify; these are also the backend's Plan settings. The bot still accepts the
older `PLAYER_ANALYTICS_URL`, `PLAYER_ANALYTICS_USERNAME`, and
`PLAYER_ANALYTICS_PASSWORD` names as fallbacks when the corresponding `PLAN_API_*`
variable is absent. If both are present, `PLAN_API_*` takes precedence. Startup
errors list the canonical names for missing or blank settings.

```sh
npm install
npm run build
npm start
```

## In-game item requests

On startup the bot posts or updates the **Create a request** embed in
`1577920794007179434`. The form asks for the item/quantity and optional trade
details. Requests are regular text channels in category `1577921080415486157`.
Everyone can read them; the requester, staff role `1475316727943270562`, and
members who click **I have this** can chat (server administrators also bypass
Discord channel restrictions).
Thread creation is disabled to keep responses in the intended flow.

The bot pins the request and pings Request Alerts role `1577920663589621780` once
the request is ready. Members toggle **Request Alerts** through the existing role
signup panel, using its existing Minecraft verification requirement. The bot's
role must sit above Request Alerts to assign/remove it.

**I have this** grants the offering member chat access in that request channel
and posts a notification mentioning only the requester. They can then arrange
the trade together in the channel. Chat access persists across bot restarts.
Repeat notifications from the same member have a five-minute cooldown (reset
on bot restart); this does not prevent chat access. The requester or staff can mark a
request fulfilled/closed using **Close & delete request**, which deletes its
channel and messages immediately. If deletion fails, the request stays open so
staff can fix the bot's permissions and retry. Previously closed channels are
not automatically deleted.
Each member can have one open request; channel topics preserve ownership and
open/closed status across restarts. Do not manually change those topics.

Give the bot View Channel, Read Message History, Send Messages and Embed Links
in the entry channel, plus Manage Channels, Manage Roles, Manage Messages,
Pin Messages and Mention Everyone in the requests category. Mention Everyone
lets the bot notify the opt-in role even when it is not generally mentionable;
each request alert explicitly allows only that role. Set the entry channel
read-only for members so its panel stays easy to find. Keep these channels and
roles in the bot's configured guild. IDs live in `src/utils/itemRequests.ts` and
`src/data/rolePanel.ts`.

Build and restart the bot to publish the panels and enable the flow. Local checks:

```sh
npm run build
node --import tsx --test tests/itemRequests.test.mjs
```

## Plugin update checks

The new `data/plugins.json` tracks the 23 plugins from the current server list.
It supports GitHub stable releases, Modrinth releases, Spigot version metadata
through Spiget, and explicit manual entries. No plugin files are downloaded or
installed. Back, Offlinetp and LogCleaner need author/download-page confirmation;
Geyser and Floodgate use manual entries because their development-build identity
cannot be inferred from a generic SNAPSHOT version.

Run `/plugin-updates` with Discord **Manage Server** permission to post public
one compact embed in the current channel. The report includes
installed/latest versions, release links, and results needing review. No text
attachment is created. Updates appear first, with one short row per plugin.
If a report exceeds one embed's text limit, an omitted-results count is shown.
Missing installed versions, unknown version
formats, source failures, and manual entries are shown separately. The checker
does not declare unfamiliar version strings outdated using loose coercion.
GitHub prereleases/drafts and Modrinth beta/alpha releases are excluded. The
Spigot source reports the version published on Spigot; compatibility/release
channel must be reviewed on its page.

Set `minecraftVersion` in `data/plugins.json` to your exact Minecraft version to
filter Modrinth releases. It starts null because the plugin list did not include
this information. GitHub and Spigot source checks do not establish Minecraft
compatibility; review release notes before updating. `stripSuffixes` is an
explicit list for platform suffixes such as LuckPerms' `-bukkit`.

Set a plugin's `installedVersion` to pin its known installed version, or leave it
null to read installed versions from Plan's `/v1/pluginHistory?server=<UUID>`.
The bot uses `/v1/networkMetadata` to select a server only when exactly one is
reported. With multiple servers, set `PLAN_SERVER_ID` to the intended server's
UUID. The Plan account needs access to server metadata and plugin history;
an explicit server skips metadata discovery. Pinned versions take priority and
must be maintained after manual updates. Aliases cover alternate plugin names.
Pterodactyl logs are not used for this check.

An older deployed bot using `/v1/network/servers` can return HTTP 400 and leave
all installed versions unknown. Rebuild and redeploy the bot image with the
current source, then use **Refresh** on the report. Restarting an old image
does not load newer source. Discovery and history failures are labeled separately.

`GITHUB_TOKEN` is optional; supplying one raises the public GitHub API rate limit.
Only GitHub requests receive it. Results are cached for five minutes, concurrent
checks share work, identical sources are requested once per scan, and at most
three checks run in parallel. Provider timeouts/errors do not prevent the other
plugins from being checked.

Set `PLUGIN_UPDATES_CHANNEL_ID` to enable hourly alerts, including a startup
check. Otherwise only the manual command runs. The bot must be able to view and
send messages/attachments in that channel in the configured guild. Alerts only
show confirmed newer versions in embeds and persist sent installed/latest pairs in
`PLUGIN_UPDATES_STATE_FILE` (default `data/plugin-update-state.json`). Preserve
that file across restarts; the Coolify stack mounts `/app/state` for this purpose.
No live notification was sent during implementation.

For container deployment and the shared Panel variables, see
[the Coolify guide](../deploy/COOLIFY.md).

## Website profile command

`/link` privately sends a button to the member's website profile. Users sign in
with the same Discord account used to verify Minecraft access. The website reads
their existing DiscordSRV ID-to-UUID mapping, so no new code or username lookup
is needed. Unlinked users are directed to complete the usual Minecraft code
verification first. The command does not change DiscordSRV's links.

Configure `DISCORDSRV_ACCOUNTS_FILE` on the Go backend as described in
[backend configuration](../backend/readme.md#discord-account-links), and deploy
the backend and frontend with the bot. Restart the bot after building to register
the new guild slash command.

## Plan connection recovery

The Plan client logs in using a POST form and keeps its `auth` cookie in memory.
API requests do not follow redirects: a redirect, HTTP 401/403, or a successful
non-JSON page triggers one fresh login and one retry. Concurrent requests share
the same login attempt. Requests time out after ten seconds. Persistent failures
produce a concise error without logging credentials, cookies, or response bodies.
The Plan account must have permission to access `/v1/playersOnline` and `/v1/player`.

The `playersOnline` job normally runs every minute. After a failure, attempts back
off for 1, 2, 4, 8, and then 10 minutes, capped at ten minutes. The scheduler skips
attempts during the cooldown and prevents overlapping runs. A successful sync
resets the delay and logs recovery. Failed or malformed Plan responses do not
change Discord roles. A valid empty player list clears stale online roles.

Deploy the updated bot and restart it once to load these changes. Later expired
Plan sessions recover automatically; a normal session expiry no longer needs a
bot restart. Persistent HTML responses after re-login usually require checking
the configured Plan URL, reverse proxy, or API-account permissions.

## Manual world ZIPs

Backups and storage scans now run in the separate Go worker. This bot has no
backup job, control listener or R2 writer credentials. Member backup-request
notifications still use the helper bot's identity through the backend.
See [setup, migration and recovery](../deploy/WORLD-DOWNLOADS.md).
