import { createServer, type Server } from "node:http";
import { timingSafeEqual } from "node:crypto";

export type BackupProgress = {
  configured: boolean;
  running: boolean;
  phase: string;
  started_at: string | null;
  last_success: string | null;
};

// Internal only: Compose exposes no host port. The backend authenticates admins.
export function backupControlServer(
  token: string,
  snapshot: () => BackupProgress,
  start: () => boolean,
): Server {
  return createServer((req, res) => {
    res.setHeader("Cache-Control", "no-store");
    res.setHeader("Content-Type", "application/json");
    const supplied = Buffer.from(req.headers.authorization || "");
    const expected = Buffer.from(`Bearer ${token}`);
    if (!token || supplied.length !== expected.length || !timingSafeEqual(supplied, expected)) {
      res.writeHead(403).end(JSON.stringify({ error: "access_required" }));
      return;
    }
    if (req.url !== "/world-backup" || !["GET", "POST"].includes(req.method || "")) {
      res.writeHead(404).end();
      return;
    }
    if (req.method === "POST") {
      if (!snapshot().configured) {
        res.writeHead(503).end(JSON.stringify({ error: "backup_not_configured" }));
        return;
      }
      if (!start()) {
        res.writeHead(409).end(JSON.stringify({ error: "backup_running" }));
        return;
      }
      res.writeHead(202);
    }
    res.end(JSON.stringify(snapshot()));
  });
}

let server: Server | undefined;
export function ensureBackupControl(
  snapshot: () => BackupProgress,
  start: () => boolean,
  onError: () => void,
) {
  const token = process.env.WORLD_BACKUP_CONTROL_TOKEN;
  if (server || !token) return;
  server = backupControlServer(token, snapshot, start);
  server.on("error", () => {
    onError();
    server?.close();
    server = undefined;
  });
  server.listen(4010, "0.0.0.0");
}
