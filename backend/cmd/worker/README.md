# Go worker

The same backend image runs `./backend` for HTTP API requests and `./worker` as
a separate service for world backups and recursive storage calculations. Only
the backend has public admin routes; the worker's port 4010 stays internal.

The worker requires `WORLD_BACKUP_CONTROL_TOKEN` (at least 32 random characters),
also configured on the backend. Set `WORKER_CONTROL_URL=http://worker:4010` on
the backend. `WORLD_BACKUP_CONTROL_URL` is accepted as a legacy URL alias.
`WORKER_STATE_DIR` defaults to `state` locally and `/app/state` in Compose.
The process holds a file lock in that directory for its entire lifetime.
Use one worker and a local persistent volume; independent volumes cannot prevent
overlap. Keep the volume on redeploys.

Run locally from `backend` with `go run ./cmd/worker`. It loads the local `.env`.
The worker needs `PTERODACTYL_PANEL_URL`, `PTERODACTYL_MINECRAFT_SERVER_ID` and
`PTERODACTYL_CLIENT_API_KEY` for storage scans. Backups also require
`WORLD_BACKUP_ENABLED=true`, `WORLD_BACKUP_FOLDERS`, the optional byte/offline
limits, and the R2 writer credentials described in
[world downloads](../../../deploy/WORLD-DOWNLOADS.md). Storage scans remain
available when backups are disabled.

Internal endpoints require `Authorization: Bearer <control token>` except for
`GET /health`. Do not expose the control token to a browser.

| Endpoint             | Behavior                                                                                               |
| -------------------- | ------------------------------------------------------------------------------------------------------ |
| `GET /world-backup`  | Current phase, timestamps, running/configured flags and sanitized last error                           |
| `POST /world-backup` | Persist an accepted manual attempt, return 202 immediately; overlapping/recovering attempts return 409 |
| `GET /storage`       | Current or cached scan report                                                                          |
| `POST /storage/scan` | Start a bounded scan, return 202; running scans and five-minute cooldown return 409                    |
| `GET /health`        | Worker HTTP liveness; upstream failures are reported separately through task status                    |

Backups default to the existing 15-minute announcements. Administrators can choose
**Restart and back up now** (forwarded as `POST /world-backup?immediate=true`) to
skip the countdown and send only the immediate Minecraft and Discord restart
announcements. This disconnects players immediately and uses the same clean
shutdown, world filtering, capture timeout, restart recovery, and atomic R2
multipart replacement. It cannot bypass an active backup or pending recovery.
Deploy the frontend, backend, and worker together for this option.
The timer only retries recovery
and cleanup. Accepted attempts survive restarts as interrupted tasks; they never
automatically repeat an announced shutdown. Errors and timestamps persist in
`world-backup/state.json` and are visible to administrators. Credentials and
signed URLs are redacted. The worker uses no Discord bot token.

Storage scanning reads directory metadata, skips symlinks, and preserves the
existing categories, one-second pacing, 2,000-directory/20-minute limits and
five-minute cooldown. Results and cooldown persist in `storage.json`. An
interrupted scan becomes partial on restart and can be restarted manually.
No scan starts automatically. Scan failures appear in worker logs and the report.

On SIGTERM, new HTTP requests stop, scans are canceled, and any capture attempts
restart recovery with a separate five-minute deadline before exit. Compose sets
`stop_grace_period: 6m`; forced termination retains recovery intent for startup.
Do not delete state to clear an error. First confirm Minecraft is running and
inspect worker logs: `docker compose -f compose.production.yaml logs worker`.

Run `go test ./...` from `backend`. Tests use fake upstreams and temporary files;
they never stop a real Minecraft server or publish an R2 object.
