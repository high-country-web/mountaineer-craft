import { createReadStream } from "node:fs";
import { randomUUID } from "node:crypto";
import { mkdir, readFile, rename, rm, stat, writeFile } from "node:fs/promises";
import { join, resolve } from "node:path";
import { Readable } from "node:stream";
import { setTimeout as sleep } from "node:timers/promises";
import { HeadBucketCommand, S3Client } from "@aws-sdk/client-s3";
import { Upload } from "@aws-sdk/lib-storage";
import { worldZip } from "./worldBackupArchive.js";

export type BackupConfig = {
  endpoint: string;
  token: string;
  folders: string[];
  time: string;
  timezone: string;
  offlineMinutes: number;
  maxBytes: number;
  directory: string;
  bucket: string;
  key: string;
  account: string;
  accessKey: string;
  secret: string;
};
export type BackupState = {
  endpoint: string;
  date?: string;
  restartNeeded?: boolean;
  backupID?: string;
  lastSuccess?: string;
  status?: string;
  backupName?: string;
};
type Backup = { uuid: string; completed_at: string | null; is_successful: boolean };
type PanelFile = { name: string; is_file: boolean; is_symlink: boolean };
const folderName = /^[A-Za-z0-9_][A-Za-z0-9_.-]*$/;
const uuid = /^[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}$/;

export function backupConfig(env = process.env): BackupConfig | null {
  if (env.WORLD_BACKUP_ENABLED !== "true") return null;
  const panel = new URL(env.PTERODACTYL_PANEL_URL || "");
  const server = env.PTERODACTYL_MINECRAFT_SERVER_ID || "";
  const folders = (env.WORLD_BACKUP_FOLDERS || "").split(",").map((s) => s.trim());
  const time = env.WORLD_BACKUP_TIME || "00:00";
  const timezone = env.WORLD_BACKUP_TIMEZONE || "America/New_York";
  new Intl.DateTimeFormat("en-US", { timeZone: timezone });
  const offlineMinutes = Number(env.WORLD_BACKUP_OFFLINE_MINUTES || 30);
  const maxBytes = Number(env.WORLD_BACKUP_MAX_BYTES || 107374182400);
  const account = env.R2_ACCOUNT_ID || "";
  const prefix = (env.R2_WORLD_PREFIX ?? "worlds/").replace(/^\/+|\/+$/g, "");
  const key = `${prefix ? prefix + "/" : ""}mountaineer-latest.zip`;
  if (
    panel.protocol !== "https:" ||
    panel.username ||
    panel.password ||
    panel.search ||
    panel.hash ||
    !/^[a-zA-Z0-9]{8}$/.test(server) ||
    !env.PTERODACTYL_CLIENT_API_KEY?.trim() ||
    !folders.every((folder) => folderName.test(folder)) ||
    new Set(folders).size !== folders.length ||
    !/^([01]\d|2[0-3]):[0-5]\d$/.test(time) ||
    !Number.isInteger(offlineMinutes) ||
    offlineMinutes < 1 ||
    offlineMinutes > 120 ||
    !Number.isSafeInteger(maxBytes) ||
    maxBytes < 1024 ||
    maxBytes > 500 * 1024 ** 3 ||
    !/^[a-f0-9]{32}$/i.test(account) ||
    !env.R2_WORLD_BUCKET ||
    !env.R2_ACCESS_KEY_ID ||
    !env.R2_SECRET_ACCESS_KEY ||
    key.split("/").some((part) => !part || part === "." || part === "..") ||
    /[\\\r\n]/.test(key)
  )
    throw new Error("Invalid nightly world backup settings; check the deployment guide");
  return {
    endpoint: `${panel.toString().replace(/\/$/, "")}/api/client/servers/${server}`,
    token: env.PTERODACTYL_CLIENT_API_KEY.trim(),
    folders,
    time,
    timezone,
    offlineMinutes,
    maxBytes,
    directory: resolve(env.BOT_STATE_DIR || "state", "world-backup"),
    bucket: env.R2_WORLD_BUCKET,
    key,
    account,
    accessKey: env.R2_ACCESS_KEY_ID,
    secret: env.R2_SECRET_ACCESS_KEY,
  };
}

// A short window avoids an unexpected daytime restart after extended bot downtime.
// Persisting the local date also avoids a second run after a bot restart or DST fold.
export function scheduledDate(now: Date, time: string, timezone: string): string | null {
  const parts = Object.fromEntries(
    new Intl.DateTimeFormat("en-CA", {
      timeZone: timezone,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      hourCycle: "h23",
    })
      .formatToParts(now)
      .map((part) => [part.type, part.value]),
  );
  const [hour, minute] = time.split(":").map(Number);
  const offset = Number(parts.hour) * 60 + Number(parts.minute) - (hour * 60 + minute);
  return offset >= 0 && offset < 5 ? `${parts.year}-${parts.month}-${parts.day}` : null;
}

export interface Panel {
  request<T>(route: string, method?: string, body?: unknown, signal?: AbortSignal): Promise<T>;
}
class PanelError extends Error {
  constructor(public status: number) {
    super(`Panel request returned HTTP ${status}`);
  }
}
export function panelClient(config: BackupConfig): Panel {
  return {
    async request<T>(
      route: string,
      method = "GET",
      body?: unknown,
      signal?: AbortSignal,
    ): Promise<T> {
      const controller = new AbortController();
      const cancel = () => controller.abort();
      const timeout = setTimeout(cancel, 25000);
      signal?.addEventListener("abort", cancel, { once: true });
      if (signal?.aborted) cancel();
      try {
        const response = await fetch(config.endpoint + route, {
          method,
          headers: {
            Authorization: `Bearer ${config.token}`,
            Accept: "application/vnd.pterodactyl.v1+json",
            "Content-Type": "application/json",
          },
          body: body === undefined ? undefined : JSON.stringify(body),
          redirect: "error",
          signal: controller.signal,
        });
        if (!response.ok) throw new PanelError(response.status);
        return (response.status === 204 ? undefined : await response.json()) as T;
      } finally {
        clearTimeout(timeout);
        signal?.removeEventListener("abort", cancel);
      }
    },
  };
}

export async function loadState(config: BackupConfig): Promise<BackupState> {
  try {
    const state = JSON.parse(
      await readFile(join(config.directory, "state.json"), "utf8"),
    ) as BackupState;
    if (
      !state ||
      state.endpoint !== config.endpoint ||
      (state.backupID !== undefined && !uuid.test(state.backupID)) ||
      (state.restartNeeded !== undefined && typeof state.restartNeeded !== "boolean") ||
      (state.backupName !== undefined &&
        !/^world-download-[a-f0-9-]{36}$/.test(state.backupName)) ||
      (state.date !== undefined && !/^\d{4}-\d{2}-\d{2}$/.test(state.date))
    )
      throw new Error("Invalid backup recovery state");
    return state;
  } catch (error) {
    if (error && typeof error === "object" && "code" in error && error.code === "ENOENT")
      return { endpoint: config.endpoint };
    throw new Error("Cannot read backup recovery state; job paused");
  }
}
export async function saveState(config: BackupConfig, state: BackupState): Promise<void> {
  await mkdir(config.directory, { recursive: true });
  const file = join(config.directory, "state.json");
  await writeFile(file + ".tmp", JSON.stringify(state, null, 2) + "\n", {
    mode: 0o600,
    flush: true,
  });
  await rename(file + ".tmp", file);
}

async function powerState(panel: Panel, signal?: AbortSignal): Promise<string> {
  const data = await panel.request<{ attributes: { current_state: string } }>(
    "/resources",
    "GET",
    undefined,
    signal,
  );
  return data.attributes.current_state;
}
async function waitPower(panel: Panel, target: string, signal: AbortSignal): Promise<void> {
  while ((await powerState(panel, signal)) !== target) await sleep(20000, undefined, { signal });
}

// Called on startup and on every tick before considering a new nightly job.
export async function recoverServer(
  config: BackupConfig,
  state: BackupState,
  panel: Panel,
): Promise<void> {
  if (!state.restartNeeded) return;
  const signal = AbortSignal.timeout(5 * 60 * 1000);
  let current = await powerState(panel, signal);
  if (current === "running") {
    // Panel resource responses can be cached for 20 seconds. A stop whose HTTP
    // response was lost must not be mistaken for a server already back online.
    await sleep(25000, undefined, { signal });
    current = await powerState(panel, signal);
  }
  if (current !== "running" && current !== "starting") {
    await panel.request("/power", "POST", { signal: "start" }, signal);
  }
  await waitPower(panel, "running", signal);
  state.restartNeeded = false;
  await saveState(config, state);
}

async function backupDetails(panel: Panel, id: string, signal?: AbortSignal): Promise<Backup> {
  const data = await panel.request<{ attributes: Backup }>(
    `/backups/${id}`,
    "GET",
    undefined,
    signal,
  );
  if (data.attributes.uuid !== id) throw new Error("Unexpected backup response");
  return data.attributes;
}
export async function cleanupBackup(
  config: BackupConfig,
  state: BackupState,
  panel: Panel,
): Promise<boolean> {
  // A create request can succeed even if its response or the following state write
  // is lost. Reconcile by the random name recorded before sending that request.
  if (!state.backupID && state.backupName) {
    let page = 1;
    while (true) {
      const result = await panel.request<{
        data: { attributes: Backup & { name: string } }[];
        meta: { pagination: { total_pages: number } };
      }>(`/backups?page=${page}`);
      const match = result.data.find((item) => item.attributes.name === state.backupName);
      if (match) {
        state.backupID = match.attributes.uuid;
        break;
      }
      if (page >= result.meta.pagination.total_pages) break;
      if (++page > 100) throw new Error("Backup list is too large");
    }
    if (state.backupID && !uuid.test(state.backupID))
      throw new Error("Invalid reconciled backup ID");
    if (!state.backupID) delete state.backupName;
    await saveState(config, state);
  }
  if (!state.backupID) return true;
  try {
    const backup = await backupDetails(panel, state.backupID);
    if (!backup.completed_at) return false;
    await panel.request(`/backups/${state.backupID}`, "DELETE");
  } catch (error) {
    if (!(error instanceof PanelError && error.status === 404)) throw error;
  }
  delete state.backupID;
  delete state.backupName;
  await saveState(config, state);
  return true;
}

async function worldIgnores(config: BackupConfig, panel: Panel): Promise<string> {
  const data = await panel.request<{ data: { attributes: PanelFile }[] }>(
    "/files/list?directory=%2F",
  );
  const entries = data.data.map((entry) => entry.attributes);
  for (const folder of config.folders) {
    if (!entries.some((file) => file.name === folder && !file.is_file && !file.is_symlink))
      throw new Error(`World folder not found: ${folder}`);
  }
  // Ignore root siblings at capture time as well as filtering again during ZIP creation.
  // Escaping gitignore metacharacters keeps literal filenames from changing the rules.
  const escaped = (name: string) => name.replace(/[\\*?\[\]!# ]/g, "\\$&");
  return (
    entries
      .filter((file) => !config.folders.includes(file.name))
      .map((file) => {
        if (/[\r\n/]/.test(file.name)) throw new Error("Unsupported root filename");
        return "/" + escaped(file.name);
      })
      .join("\n") || "/__world_download_unused_ignore__"
  );
}

async function checkBackupSlot(panel: Panel): Promise<void> {
  const server = await panel.request<{ attributes: { feature_limits: { backups: number } } }>("");
  const backups = await panel.request<{ meta: { backup_count: number } }>("/backups");
  const limit = server.attributes.feature_limits.backups;
  const count = backups.meta.backup_count;
  if (!Number.isInteger(limit) || !Number.isInteger(count) || limit <= count)
    throw new Error("A free Pterodactyl backup slot is required");
}

async function backupDownload(panel: Panel, id: string, signal: AbortSignal): Promise<Readable> {
  const data = await panel.request<{ attributes: { url: string } }>(
    `/backups/${id}/download`,
    "GET",
    undefined,
    signal,
  );
  let url = new URL(data.attributes.url);
  for (let redirects = 0; redirects < 5; redirects++) {
    if (url.protocol !== "https:" || url.username || url.password)
      throw new Error("Invalid backup download URL");
    const response = await fetch(url, { redirect: "manual", signal });
    if ([301, 302, 303, 307, 308].includes(response.status)) {
      await response.body?.cancel();
      url = new URL(response.headers.get("location") || "", url);
      continue;
    }
    if (!response.ok || !response.body)
      throw new Error(`Backup download returned HTTP ${response.status}`);
    return Readable.fromWeb(response.body as Parameters<typeof Readable.fromWeb>[0]);
  }
  throw new Error("Too many backup download redirects");
}

export function storageClient(config: BackupConfig): S3Client {
  return new S3Client({
    region: "auto",
    endpoint: `https://${config.account}.r2.cloudflarestorage.com`,
    forcePathStyle: true,
    credentials: { accessKeyId: config.accessKey, secretAccessKey: config.secret },
    requestChecksumCalculation: "WHEN_REQUIRED",
    responseChecksumValidation: "WHEN_REQUIRED",
  });
}

export async function captureWorld(
  config: BackupConfig,
  state: BackupState,
  panel: Panel,
  ignored: string,
  onPhase: (phase: string) => void = () => {},
): Promise<void> {
  const offline = AbortSignal.timeout(config.offlineMinutes * 60000);
  state.restartNeeded = true;
  state.backupName = `world-download-${randomUUID()}`;
  state.status = "capturing";
  await saveState(config, state);
  try {
    await panel.request("/power", "POST", { signal: "stop" }, offline);
    await waitPower(panel, "offline", offline);
    const created = await panel.request<{ attributes: Backup }>(
      "/backups",
      "POST",
      {
        name: state.backupName,
        ignored,
      },
      offline,
    );
    if (!uuid.test(created.attributes.uuid)) throw new Error("Invalid backup identifier");
    state.backupID = created.attributes.uuid;
    await saveState(config, state);
    let backup = await backupDetails(panel, state.backupID, offline);
    while (!backup.completed_at) {
      await sleep(20000, undefined, { signal: offline });
      if ((await powerState(panel, offline)) !== "offline")
        throw new Error("Server started during backup capture");
      backup = await backupDetails(panel, state.backupID, offline);
    }
    if ((await powerState(panel, offline)) !== "offline")
      throw new Error("Server started during backup capture");
    if (!backup.is_successful) throw new Error("Pterodactyl backup failed");
  } finally {
    onPhase("restarting");
    await recoverServer(config, state, panel);
  }
}

export async function announceRestart(
  panel: Panel,
  clock = { now: Date.now, wait: (milliseconds: number) => sleep(milliseconds) },
): Promise<void> {
  const shutdownAt = clock.now() + 15 * 60000;
  const announce = async (minecraft: string, discord: string) => {
    if ((await powerState(panel)) !== "running")
      throw new Error("Server stopped during restart announcement; job skipped");
    // Send commands individually: the Panel console API accepts one command per request.
    await panel.request("/command", "POST", { command: `say ${minecraft}` });
    await panel.request("/command", "POST", {
      command: `discordsrv broadcast :warning: **${discord}** :warning:`,
    });
  };
  await announce("§6⚠ Restart in 15 minutes!", "The server will restart in 15 minutes!");
  await clock.wait(Math.max(0, shutdownAt - 5 * 60000 - clock.now()));
  await announce("§e⚠ Restart in 5 minutes!", "The server will restart in 5 minutes!");
  await clock.wait(Math.max(0, shutdownAt - clock.now()));
  await announce("§e⚠ Server Restarting!", "The server is now restarting!");
}

export async function runBackup(
  config: BackupConfig,
  state: BackupState,
  panel = panelClient(config),
  onPhase: (phase: string) => void = () => {},
): Promise<void> {
  const storage = storageClient(config);
  const zipPath = join(config.directory, "world.zip");
  try {
    // All preflight checks happen before issuing a stop.
    await storage.send(new HeadBucketCommand({ Bucket: config.bucket }), {
      abortSignal: AbortSignal.timeout(25000),
    });
    const ignored = await worldIgnores(config, panel);
    await checkBackupSlot(panel);
    if ((await powerState(panel)) !== "running")
      throw new Error("Server is not running; nightly restart skipped");
    onPhase("announcing");
    await announceRestart(panel);
    if ((await powerState(panel)) !== "running")
      throw new Error("Server stopped during restart announcement; job skipped");
    onPhase("capturing");
    await captureWorld(config, state, panel, ignored, onPhase);
    onPhase("publishing");
    state.status = "publishing";
    await saveState(config, state);
    const publish = AbortSignal.timeout(6 * 60 * 60 * 1000);
    await rm(zipPath, { force: true });
    await worldZip(
      await backupDownload(panel, state.backupID!, publish),
      zipPath,
      config.folders,
      config.maxBytes,
      publish,
    );
    const info = await stat(zipPath);
    const body = createReadStream(zipPath);
    const upload = new Upload({
      client: storage,
      queueSize: 2,
      partSize: 64 * 1024 * 1024,
      leavePartsOnError: false,
      params: {
        Bucket: config.bucket,
        Key: config.key,
        Body: body,
        ContentLength: info.size,
        ContentType: "application/zip",
        ContentDisposition: 'attachment; filename="mountaineer-latest.zip"',
        CacheControl: "private, no-store",
      },
    });
    const abort = () => {
      void upload.abort();
      body.destroy();
    };
    publish.addEventListener("abort", abort, { once: true });
    try {
      publish.throwIfAborted();
      await upload.done();
    } finally {
      publish.removeEventListener("abort", abort);
      body.destroy();
    }
    state.lastSuccess = new Date().toISOString();
    state.status = "published";
    await saveState(config, state);
  } finally {
    storage.destroy();
    await rm(zipPath, { force: true });
    // Only our recorded backup is eligible for cleanup. Never rotate unrelated backups.
    if (!state.restartNeeded) await cleanupBackup(config, state, panel);
  }
}
