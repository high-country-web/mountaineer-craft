# Bot and backend on Coolify

GitHub Actions builds the bot and Go backend, pushes both to GHCR, and then
requests one Coolify deployment, following the Yosef production workflow pattern.
Coolify runs the prebuilt images, PostgreSQL and Redis from `compose.production.yaml`.
The backend image contains both `./backend` and `./worker`. Compose runs them as
separate services; no additional image or publishing workflow is required.
The frontend keeps its existing deployment.

## 1. Publish the images

Commit the Dockerfiles, bot lockfile, workflow, Compose file, and source changes.
Push to `main`, or manually run **Production images** on `main` in GitHub Actions.
The workflow builds both services on pull requests without pushing or deploying.
Main builds publish:

| Service | Image                                                       |
| ------- | ----------------------------------------------------------- |
| Bot     | `ghcr.io/high-country-web/mountaineer-craft-bot:latest`     |
| Backend | `ghcr.io/high-country-web/mountaineer-craft-backend:latest` |

Each also gets `:sha-<full-commit>` and its immutable digest appears in the Actions
summary. Builds target Linux amd64. Both images must finish successfully before
the deployment webhook runs. No production credentials are needed for image
builds; the workflow uses GitHub's built-in `GITHUB_TOKEN` to publish packages.

If GHCR rejects publishing, enable package creation for this organization/repo.
For private images, configure registry authentication on the Coolify deployment
server with a GitHub identity/token authorized to read both packages. Public
packages can be pulled without credentials. Never bake registry tokens into images.

## 2. Create one Coolify Compose resource

Create a Docker Compose resource from this repository with
`compose.production.yaml` as the Compose file. It uses prebuilt `image:` entries,
not `build:` contexts. It may also be used as a custom Compose service by copying
the file into Coolify. Keep that copy synchronized if you choose this option.

Paste the variables from `coolify.env.example` into this resource and replace all
placeholders. Values are runtime settings, not Docker build arguments.

- Set `DISCORD_CLIENT_ID` and `DISCORD_CLIENT_SECRET` from the **Mountaineer Craft**
  OAuth application. Set `DISCORD_TOKEN` and `BOT_DISCORD_CLIENT_ID` from the
  **Mountaineer Helper** bot application. The bot token and bot application ID
  must belong together; the two applications intentionally remain separate.
- Set `ADMIN_DISCORD_IDS=338192747754160138` to enable the designated user's
  admin storage section. Additional Discord IDs can be comma-separated. An empty
  value disables admin access. The Panel key also needs `file.read` to list files
  for storage scans. Deploy the matching frontend and backend changes together.
- To enable Stripe sandbox checkout, set `STRIPE_SECRET_KEY`,
  `STRIPE_WEBHOOK_SECRET`, `STRIPE_DOWNLOAD_PRICE_ID`, `STRIPE_DONATION_PRICE_ID`,
  and `WEBSITE_URL`. Keys stay on the backend. Configure the webhook at
  `https://api.mountaineercraft.net/billing/webhook` and enable Stripe's Customer
  portal; see the backend README for events and setup. After verifying ZIP delivery,
  set `WORLD_DOWNLOADS_LIVE_ENABLED=true` and redeploy the backend. Confirm
  `/billing/config` reports `sandbox: false` and `downloads_checkout_enabled: true`.
  Set the flag to false and redeploy to pause new purchases. See
  [manual world downloads](WORLD-DOWNLOADS.md) for worker setup, world folder
  selection, private R2 uploads and activation.
- The Plan user must allow `/v1/player`, `/v1/playersTable`,
  `/v1/playersOnline`, and the players-online datapoint.
- The bot auto-selects the server when Plan has one server. If Plan has multiple
  servers, set `PLAN_SERVER_ID` to the UUID shown in the desired server's
  `/server/<uuid>/plugin-history` URL. The Plan account needs permission to view
  the server list and plugin history.
- The Pterodactyl settings are used by account linking and resource stats. Its
  Client API user needs access to the Minecraft server and file-read-content
  permission. Use the Panel's short eight-character server ID.
- The bot and API both use `PLAN_API_URL`, `PLAN_API_USERNAME`, and
  `PLAN_API_PASSWORD`, including when run locally. The Compose stack passes those
  names directly to both services so they use the same Plan account.
- `PLUGIN_UPDATES_CHANNEL_ID` enables hourly plugin alerts. Leave it blank for
  manual checks only. `GITHUB_TOKEN` is optional for the bot's release checks and
  is separate from the GitHub Actions token.

Use the existing external Caddy setup, as with Parkway Overlooks:

1. Keep `reverse_proxy 127.0.0.1:8080` for `api.mountaineercraft.net` in the
   external Caddy configuration. That port belongs to the shared Coolify HTTP
   proxy, not to this backend container.
2. In Coolify, add **http://api.mountaineercraft.net** to the **backend** service
   with internal port **4002**. If the UI encodes the target port in the domain
   field, enter `http://api.mountaineercraft.net:4002` instead.
3. Set **Redirect HTTP to HTTPS** to **Disabled** in Coolify. External Caddy
   terminates HTTPS; Coolify routes its HTTP upstream request by hostname.
4. Redeploy. Do not add a backend host-port mapping for 8080: that port is already
   allocated to the shared proxy. The Compose file only exposes internal port 4002.

The public website/API URLs remain HTTPS. If choosing Coolify to terminate TLS
directly instead, route traffic to its HTTPS listener and configure its HTTPS
domain/certificate rather than forwarding through the external Caddy's HTTP
upstream. The bot needs no domain or HTTP health check. Redis stays internal.

The backend waits for both database health checks. `GET /health` checks Redis and PostgreSQL.
Keep `redis-data` for sessions and cooldowns, `postgres-data` for accounts and purchases,
and `bot-state` for the bot and worker.

### Website database

1. Before deploying, add a strong, unique `POSTGRES_PASSWORD` to the Compose resource.
   Compose starts PostgreSQL 17 on the internal network. No public port is needed.
   The password initializes the volume on first boot. Changing it later also requires
   changing the database role password.
2. For an upgrade, pause website traffic and stop all old API instances before
   starting the new API. Include Stripe webhook traffic in the pause and return
   a temporary failure so deliveries can retry. Back up Redis and verify that the
   existing `redis-data` volume is attached. An empty Redis starts an empty site.
3. Deploy once. On first startup the API creates tables and copies account hashes,
   Minecraft link history, billing mappings and grants from Redis in one transaction.
   Look for `Website PostgreSQL migration v1 committed`. An error rolls back the
   import and blocks startup. Correct the problem and restart. The marker in
   `website_migrations` prevents importing stale records on future starts.
4. Verify health, admin user counts, a known linked account and existing purchase
   access before restoring traffic. Check missed webhook deliveries. Keep the Redis
   backup. The original keys remain unchanged and stop receiving permanent updates.
   An old API can only be rolled back safely before new writes. After that, reconcile
   newer data before switching stores.
5. Schedule daily off-host PostgreSQL backups and test restoring into a separate
   database. For a custom-format backup, run `pg_dump -U website -d mountaineer -Fc`
   inside the PostgreSQL service and save stdout as a binary file outside the volume.
   Restore PostgreSQL before bringing the API up after volume loss. The old Redis
   copy will be stale.

The internal **worker** service owns manual and nightly backups and storage calculations.
Set a random 32+ character `WORLD_BACKUP_CONTROL_TOKEN` even when backups are
disabled; it authenticates both features. The backend connects through
`WORKER_CONTROL_URL=http://worker:4010`. Give the worker no public domain or host
port. Its health check uses `/health` on port 4010. It mounts the existing
`bot-state` volume as UID 1000 to preserve legacy backup recovery state and
cached storage reports. Before migrating, finish or stop the old bot backup
process as described in [world download migration](WORLD-DOWNLOADS.md#moving-from-the-bot-to-the-go-worker).
Backups run online. Set `WORLD_BACKUP_TIME=off` for manual runs only. Check **worker** service logs for task failures.

The plugin tracking list is baked into the bot image at `/app/src/data/plugins.json`.
Edit `bot/src/data/plugins.json` in Git and deploy a new image to update it. Runtime
state is separate at `/app/state`, so redeploys refresh the tracking list without
discarding notification history. Do not mount over `/app` or `/app/src/data` unless
you intend to manage the tracking list externally.

## 3. Connect deployments to GitHub Actions

After the first successful image build, obtain this Compose resource's deploy
webhook from Coolify and an authorized Coolify API token. Set these GitHub
repository Actions secrets:

| Secret                   | Value                                    |
| ------------------------ | ---------------------------------------- |
| `COOLIFY_DEPLOY_WEBHOOK` | Coolify deployment URL for this stack    |
| `COOLIFY_API_TOKEN`      | Token authorized to deploy this resource |

With neither secret present, the workflow only publishes images. With exactly one
present, it fails configuration validation. With both, it POSTs to the webhook
after both images publish. A successful request means deployment was queued;
check Coolify's logs for the actual rollout result.

Disable any parallel automatic deployment trigger that starts before image
publishing finishes. The intended production trigger is this workflow's webhook.
For a Git-connected Compose resource, ensure deployment uses the current main
revision so Compose changes are also picked up.

## 4. Switch from Pterodactyl

1. Keep the Minecraft server and DiscordSRV on Pterodactyl.
2. Verify Coolify can reach the Panel and Plan HTTPS endpoints.
3. Stop the old Pterodactyl bot before starting the Coolify bot; run one instance
   so scheduled jobs and Discord command registration do not run twice.
4. Deploy the Coolify stack. Verify backend `/health` returns 200 and the bot logs
   successful login and slash-command registration.
5. Route `api.mountaineercraft.net` to the Coolify backend. If the API URL changes,
   update the frontend's server-side `API_BASE_URL` and redeploy the frontend.
6. Check website sign-in, account linking, player listings and `/stats`, then run
   `/plugin-updates` in Discord as a member with Manage Server permission.
7. Stop the old API once traffic has moved. Do not run the old Git-polling watcher
   scripts inside these new images; image deployments handle code updates.

The existing OAuth redirect URI must remain registered in Discord. Keep a stable
`JWT_SECRET` and the Redis volume across later redeployments to preserve sessions.
To roll back, set both image overrides to the matching `:sha-<commit>` tags in
Coolify and redeploy. Reset them to `:latest` when resuming automatic updates.

## Local checks

```sh
docker build -t mountaineer-craft-bot ./bot
docker build -t mountaineer-craft-backend ./backend
docker compose --env-file coolify.env.example -f compose.production.yaml config --quiet
```

The example environment only validates the Compose structure. Supply real runtime
values to run services. The images use non-root users; the bot runs Node 24 and
the backend is a static Go binary with CA certificates for external HTTPS APIs.

References: [Yosef workflow](https://github.com/TheTeaCup/yosef/blob/main/.github/workflows/production.yml),
[Coolify Compose](https://coolify.io/docs/applications/builds/docker-compose),
[deployment webhooks](https://coolify.io/docs/core/automation/deploy-webhooks).

See [Custom names and donation history](CUSTOM-NAMES.md) for optional name sales, past buyers and monthly renewal events.
