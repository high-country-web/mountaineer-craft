# Manual world downloads

The Go worker creates a world-only ZIP when an administrator starts a backup
from `/admin/world-downloads`, using the Pterodactyl Client API. It then replaces `mountaineer-latest.zip` in a private R2 bucket. No SSH
access is needed. This job is disabled by default.

## Configure Coolify

Use **one worker instance**, with its existing persistent `bot-state` volume. The
job prevents overlap inside that instance and holds an OS file lock on the shared
state directory to reject a second worker. Use one replica; workers on different
volumes cannot coordinate. There are no automatic backup
starts. Its one-minute timer performs recovery and cleanup only. Existing Panel
schedules are separate; review them yourself if you no longer want automatic restarts.

Set these environment variables on the Compose resource:

```dotenv
WORLD_BACKUP_ENABLED=false
WORLD_BACKUP_CONTROL_TOKEN=shared-random-secret-at-least-32-characters
WORLD_BACKUP_REQUEST_CHANNEL_ID=1579739640573984858
WORLD_BACKUP_FOLDERS=world,world_nether,world_the_end
WORLD_BACKUP_OFFLINE_MINUTES=5
WORLD_BACKUP_MAX_BYTES=107374182400
R2_ACCOUNT_ID=your-account-id
R2_WORLD_BUCKET=your-private-bucket
R2_WORLD_PREFIX=worlds/
R2_ACCESS_KEY_ID=backend-read-access-key
R2_SECRET_ACCESS_KEY=backend-read-secret
WORLD_BACKUP_R2_ACCESS_KEY_ID=worker-read-write-access-key
WORLD_BACKUP_R2_SECRET_ACCESS_KEY=worker-read-write-secret
```

The folder list above is an **example**. Check the server's Files tab and set
the real top-level world directory names. The first folder must contain a
nonempty `level.dat`; every configured folder must contain regular world files.
Include extra world directories if the server uses them. Plugins, logs,
configuration, and other root siblings are excluded from the capture and are
filtered out again before publishing. Symlinks and `session.lock` are omitted.
The ZIP preserves server world folder layout. Paper/Bukkit dimension folders
may need rearranging for single-player; this job does not convert their layout.
World data includes player inventories, positions and world metadata.

Starting a backup from the dashboard starts 15-minute restart warnings in
Minecraft and through DiscordSRV's `broadcast` command. Minecraft is then stopped
gracefully and stays offline until the Pterodactyl world capture finishes. This
can take several minutes or longer for large worlds. It is not a filesystem
snapshot. The server restarts before ZIP conversion and R2 upload begin.

`WORLD_BACKUP_ENABLED=true` enables the manual admin action; it does not enable
a nightly schedule. Legacy `WORLD_BACKUP_TIME` and `WORLD_BACKUP_TIMEZONE` values
are ignored and can be removed. Startup never starts a new capture.

The existing `PTERODACTYL_PANEL_URL`, `PTERODACTYL_MINECRAFT_SERVER_ID` (short
8-character ID), and `PTERODACTYL_CLIENT_API_KEY` settings are shared with the
worker. The Client API account needs access to server resources, root directory
listings (`file.read`), console commands (`control.console`), starting/stopping
(`control.start`, `control.stop`), and backups (`backup.create`, `backup.read`,
`backup.download`, `backup.delete`). Reserve at least one free backup slot.
The job never deletes unrelated backups to free a slot. The worker must be able
to reach the Panel, the Wings/S3 backup download URL, and R2 over HTTPS.

Keep R2 private; do not enable public bucket access. Give the backend read/list
access and the worker bucket-scoped read/write access. Compose maps the separate
`WORLD_BACKUP_R2_*` credentials to the worker's `R2_*` variables. If running the worker
outside Compose, set `R2_ACCESS_KEY_ID` and `R2_SECRET_ACCESS_KEY` directly.
Set an R2 lifecycle rule to abort incomplete multipart uploads after a day to
clean up uploads interrupted by container termination.

The default byte limit is 100 GiB each for the downloaded compressed backup,
expanded tar stream (including tar headers), and generated ZIP. Increase it if
needed (maximum 500 GiB). The ZIP streams to a temporary file inside
`WORKER_STATE_DIR/world-backup`, not into memory; ensure the bot-state volume has
enough free disk space for that file plus headroom. R2 uploads use sequential 64 MiB parts with bounded memory. Pterodactyl also needs room for its temporary backup.

## Manual backup sequence and recovery

1. Validate configuration, R2 bucket access and world folder availability.
2. Confirm Minecraft is running and announce the restart in Minecraft and Discord
   at 15 minutes remaining, five minutes remaining, and shutdown. The countdown
   lasts 15 minutes; request latency is accounted for between announcements.
3. Persist restart intent, request a graceful stop, and wait for `offline`.
4. Request a world-only Pterodactyl backup and poll until it completes.
5. Start Minecraft and wait for `running` before downloading/converting the backup.
6. Validate the world files and create the ZIP; publish it to the fixed R2 key.
7. Remove the job's temporary Pterodactyl backup and local ZIP.

The downtime budget includes stopping, backup generation, and restart recovery.
It defaults to five minutes, reserving three minutes for stopping/capture and
two minutes for startup. A faster capture leaves more time for startup. If a
capture exceeds its share, it is abandoned and Minecraft is restarted; the
unfinished archive is never published. Large worlds may therefore need a
host-level snapshot approach to produce backups within this budget.
On failure, the job attempts
to bring Minecraft online and retains the prior published ZIP unless uploading
already completed. It never sends a kill action. If the Panel is unavailable,
recovery retries every minute; bring the server online manually if necessary.
Recovery waits for an in-progress stop to finish before requesting a start and
rechecks power state throughout startup, requesting start again if it falls
offline. Failures identify the capture operation and downtime budget,
or the last observed power state when restart recovery times out.
The worker cannot guarantee player availability within five minutes if the
Panel is unavailable or Minecraft fails to start. It reports a budget overrun
and retains restart intent so recovery continues on subsequent maintenance passes.

If capture times out, check the Panel backup status and Wings logs to determine
whether shutdown or backup generation stalled. `WORLD_BACKUP_OFFLINE_MINUTES`
defaults to 5 and accepts 1–120 for compatibility, but values above 5 are capped
at 5, including existing deployment overrides. Shorter budgets use the same
60% capture / 40% restart split. This is separate from the announcement countdown.
Repeated storage-scan HTTP 504s also warrant checking Panel/Wings availability
and host load before retrying.

State is saved in `WORKER_STATE_DIR/world-backup/state.json` before sending a stop.
On worker startup, a recorded restart obligation is recovered before scheduling
another job. Do not delete this state or change the server identity during
recovery. If disabling the job after an interrupted run, first confirm Minecraft
is online; disabled jobs do not make recovery API calls. Running backups are
not deleted; cleanup waits for completion. A random backup name lets recovery
find a backup whose create response was lost.

R2 keeps the old object available during multipart upload; the new ZIP becomes
available when completion succeeds. The website library reads its current size
and modification date from R2. Historical ZIPs uploaded separately are not
automatically deleted; use a dedicated prefix if only the latest ZIP should appear.

## Validate and enable

### Create a fresh copy from the admin dashboard

Deploy the updated backend, worker, and website with `compose.production.yaml`.
Set `WORLD_BACKUP_CONTROL_TOKEN` to the same random secret (at least 32 characters)
on the backend and worker; Compose passes it to both. The backend uses
`WORKER_CONTROL_URL=http://worker:4010`. Port 4010 stays inside the deployment
network; do not publish it to the internet. Outside Compose, configure that URL
to reach the worker and restrict the listener to a trusted network.

With `WORLD_BACKUP_ENABLED=true` and the usual backup settings configured,
authorized Discord administrators can use **Create fresh world download** on
`/admin/world-downloads`, then confirm **Start countdown and backup**. The existing 15-minute
restart warnings, graceful stop, capture, restart, and publication run in the worker.
The dashboard shows each phase and the last successful publication time; the
process continues after closing the page. The same in-process lock protects
manual runs and recovery. Only one worker instance is supported.
Leaving this page does not cancel a backup that has already started.

The action replaces `mountaineer-latest.zip`; it does not add a historical copy.
If a request times out, refresh status before retrying. A worker restart recovers
the server but does not automatically repeat an interrupted manual backup.

An unfinished saved attempt is shown as **interrupted** after a worker restart,
and the worker logs a startup warning. This is a restored status, not evidence of
a new failure; the original attempt's logs may predate the current container.
New failures log the phase and error message (including nested causes), with
credentials and URLs redacted, to the worker service console and the admin dashboard.
Phase transitions also appear in the service console.
In Coolify, open the **worker** service logs; with Compose, use
`docker compose -f compose.production.yaml logs --since 24h worker`.

Run `go test ./...` in `backend` and `npm run build` in `bot`.
Deploy the matching frontend, backend and worker versions. Confirm the folder names,
backup slot, disk capacity and credentials above. To test, choose a maintenance
window, set `WORLD_BACKUP_ENABLED=true`, and use the admin button. This performs
a real restart. Watch worker logs and the Panel; verify Minecraft returns online
and the private ZIP appears in R2. Allow 15 minutes for warnings before shutdown,
plus capture and publishing time. Download and inspect the ZIP from an authorized
sandbox administrator account. Do not delete recovery state after failures.

### Moving from the bot to the Go worker

Wait for any active bot backup to finish and confirm Minecraft is online. Stop
the old bot before starting the worker: the legacy bot does not honor the Go
worker's file lock. Deploy the updated bot (which no longer contains a backup job),
backend, worker and frontend together. Compose runs `./worker` from the backend
image, using the same `BACKEND_IMAGE` tag. The worker runs as UID 1000, matching
the old bot's state ownership.

Keep the existing `bot-state` volume mounted at `/app/state`. Its name is retained
deliberately: `world-backup/state.json` is compatible with the bot's recovery
format, including pending restart intent and the temporary Panel backup ID/name.
Never replace the volume with an empty one during migration. Outside Compose,
point `WORKER_STATE_DIR` to the old `BOT_STATE_DIR`. The worker marks unfinished
attempts interrupted and recovers/cleans up; it never repeats the countdown on startup.

The shared control token is now required even when backups are disabled because
it also protects storage scans. See [worker setup](../backend/cmd/worker/README.md).

## Member requests and Discord notifications

Signed-in Discord members can use **Request updated world download** on
`/me/downloads`, including members without purchased download access. Requesting
does not grant download access or start a backup. An admin decides when to use
the existing dashboard button.

Compose sends notifications to channel `1579739640573984858` by default through
the existing helper bot. `WORLD_BACKUP_REQUEST_CHANNEL_ID` can select another
channel. The backend receives `WORLD_BACKUP_REQUEST_BOT_TOKEN` from the existing
Compose `DISCORD_TOKEN`; no extra bot or webhook is required. Outside Compose,
set these two backend settings explicitly. The helper bot needs **View Channel**
and **Send Messages** in the destination channel.

Notifications identify the requester and mention valid `ADMIN_DISCORD_IDS` only;
requesters cannot supply message content or mention targets. Discord confirms
message creation before the website reports success. Redis limits successful
requests to one per account per day and one channel notification every 15 minutes.
Concurrent requests reserve both limits atomically. Failed or ambiguous delivery
keeps a one-minute reservation to discourage immediate duplicate sends.
`GET/POST /me/world-backup-request` require a session and Discord membership;
the website POST proxy also requires a matching Origin. These routes are separate
from billing and never invoke the worker's backup-start endpoint.

The existing live Stripe download checkout block remains in place until delivery
has been verified in production. Purchased/test access is checked again on each
download request. The backend issues a 15-minute signed GET URL and the browser
downloads directly from R2. Signed URLs are reusable by anyone who holds them
until expiry. Replacing the object updates what its stable key points to.
