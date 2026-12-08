# Nightly world downloads

The Discord bot creates one world-only ZIP each night using the Pterodactyl
Client API, then replaces `mountaineer-latest.zip` in a private R2 bucket. No SSH
access is needed. This job is disabled by default.

## Configure Coolify

Use **one bot instance**, with its existing persistent `bot-state` volume. The
job prevents overlap inside that instance; it does not support multiple replicas
or another deployment running the same job. Keep the old Pterodactyl restart
schedule enabled until the new code is deployed and configured, then disable
that schedule before enabling this job.

Set these environment variables on the Compose resource:

```dotenv
WORLD_BACKUP_ENABLED=false
WORLD_BACKUP_TIME=00:00
WORLD_BACKUP_TIMEZONE=America/New_York
WORLD_BACKUP_FOLDERS=world,world_nether,world_the_end
WORLD_BACKUP_OFFLINE_MINUTES=30
WORLD_BACKUP_MAX_BYTES=107374182400
R2_ACCOUNT_ID=your-account-id
R2_WORLD_BUCKET=your-private-bucket
R2_WORLD_PREFIX=worlds/
R2_ACCESS_KEY_ID=backend-read-access-key
R2_SECRET_ACCESS_KEY=backend-read-secret
WORLD_BACKUP_R2_ACCESS_KEY_ID=bot-read-write-access-key
WORLD_BACKUP_R2_SECRET_ACCESS_KEY=bot-read-write-secret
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

The configured time starts the 15-minute restart warnings: with `00:00`, warnings
start around midnight, the five-minute warning follows around 00:10, and shutdown
begins around 00:15. Each warning is sent in Minecraft and through DiscordSRV's
`broadcast` command. DiscordSRV must be installed and configured for broadcasts.
The worker then stops Minecraft gracefully; a separate kick task is unnecessary.
Timing follows the worker's actual start and may vary with polling and API latency.

Midnight uses Eastern local time, including daylight saving time. For fixed
UTC-5 year-round, use `Etc/GMT+5` instead. The job checks once a minute and starts
only within five minutes of the configured time. A persistent local-date marker
prevents duplicate starts after bot restarts. Missed nights are skipped, and a
failed attempt is not automatically repeated that night.

The existing `PTERODACTYL_PANEL_URL`, `PTERODACTYL_MINECRAFT_SERVER_ID` (short
8-character ID), and `PTERODACTYL_CLIENT_API_KEY` settings are shared with the
bot. The Client API account needs access to server resources, root directory
listings (`file.read`), console commands (`control.console`), starting/stopping
(`control.start`, `control.stop`), and backups (`backup.create`, `backup.read`,
`backup.download`, `backup.delete`). Reserve at least one free backup slot.
The job never deletes unrelated backups to free a slot. The bot must be able
to reach the Panel, the Wings/S3 backup download URL, and R2 over HTTPS.

Keep R2 private; do not enable public bucket access. Give the backend read/list
access and the bot bucket-scoped read/write access. Compose maps the separate
`WORLD_BACKUP_R2_*` credentials to the bot's `R2_*` variables. If running the bot
outside Compose, set `R2_ACCESS_KEY_ID` and `R2_SECRET_ACCESS_KEY` directly.
Set an R2 lifecycle rule to abort incomplete multipart uploads after a day to
clean up uploads interrupted by container termination.

The default byte limit is 100 GiB each for the downloaded compressed backup,
expanded tar stream (including tar headers), and generated ZIP. Increase it if
needed (maximum 500 GiB). The ZIP streams to a temporary file inside
`BOT_STATE_DIR/world-backup`, not into memory; ensure the bot-state volume has
enough free disk space for that file plus headroom. R2 uploads use two 64 MiB
parts concurrently. Pterodactyl also needs room for its temporary backup.

## Nightly sequence and recovery

1. Validate configuration, R2 bucket access and world folder availability.
2. Confirm Minecraft is running and announce the restart in Minecraft and Discord
   at 15 minutes remaining, five minutes remaining, and shutdown. The countdown
   lasts 15 minutes; request latency is accounted for between announcements.
3. Persist restart intent, request a graceful stop, and wait for `offline`.
4. Request a world-only Pterodactyl backup and poll until it completes.
5. Start Minecraft and wait for `running` before downloading/converting the backup.
6. Validate the world files and create the ZIP; publish it to the fixed R2 key.
7. Remove the job's temporary Pterodactyl backup and local ZIP.

The offline timeout includes stopping and backup generation; restart recovery
then has its own five-minute timeout. Backup creation can take considerably
longer than an ordinary restart for a large world. On failure, the job attempts
to bring Minecraft online and retains the prior published ZIP unless uploading
already completed. It never sends a kill action. If the Panel is unavailable,
recovery retries every minute; bring the server online manually if necessary.

State is saved in `BOT_STATE_DIR/world-backup/state.json` before sending a stop.
On bot startup, a recorded restart obligation is recovered before scheduling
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

Deploy the updated backend, bot, and website with `compose.production.yaml`.
Set `WORLD_BACKUP_CONTROL_TOKEN` to the same random secret (at least 32 characters)
on the backend and bot; Compose passes it to both. The backend uses
`WORLD_BACKUP_CONTROL_URL=http://bot:4010`. Port 4010 stays inside the deployment
network; do not publish it to the internet. Outside Compose, configure that URL
to reach the bot and restrict the listener to a trusted network.

With `WORLD_BACKUP_ENABLED=true` and the usual backup settings configured,
authorized Discord administrators can use **Create fresh world download** on
`/admin`, then confirm **Start countdown and backup**. The existing 15-minute
restart warnings, graceful stop, capture, restart, and publication run in the bot.
The dashboard shows each phase and the last successful publication time; the
process continues after closing the page. The same in-process lock protects
manual runs, nightly runs, and recovery. Only one bot instance is supported.
Manual runs do not reset the nightly schedule or its date marker.

The action replaces `mountaineer-latest.zip`; it does not add a historical copy.
If a request times out, refresh status before retrying. A bot restart recovers
the server but does not automatically repeat an interrupted manual backup.

Run `npm run build` in `bot`, and `go test ./...` in `backend`.
Deploy the matching frontend, backend and bot versions. Confirm the folder names,
backup slot, disk capacity and credentials above. To test, choose a maintenance
time a few minutes ahead, disable the old restart schedule, and set
`WORLD_BACKUP_ENABLED=true`. This performs a real restart. Watch bot logs and
the Panel; verify Minecraft returns online and the private ZIP appears in R2.
Allow 15 minutes for warnings before shutdown, plus capture and publishing time.
Download and inspect the ZIP from an authorized sandbox administrator account.
Then restore `WORLD_BACKUP_TIME=00:00`. Test failures keep the night's date marker;
choose the next day for another attempt rather than deleting recovery state.

The existing live Stripe download checkout block remains in place until delivery
has been verified in production. Purchased/test access is checked again on each
download request. The backend issues a 15-minute signed GET URL and the browser
downloads directly from R2. Signed URLs are reusable by anyone who holds them
until expiry. Replacing the object updates what its stable key points to.
