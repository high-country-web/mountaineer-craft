export const backupPhases = {
  idle: "Ready to create a world download",
  recovering: "Resuming recovery and checking the previous attempt",
  checking: "Checking the server and storage",
  announcing: "Restart countdown in progress",
  stopping: "Stopping Minecraft cleanly",
  starting_backup: "Asking the Panel to start the backup",
  capturing: "Starting the world backup",
  restarting: "Bringing Minecraft back online",
  waiting_backup: "Waiting for the Panel backup",
  downloading: "Downloading the archive and preparing the ZIP",
  uploading: "Publishing the world download",
  cleaning: "Cleaning up temporary backup files",
  publishing: "Preparing and publishing the ZIP",
  complete: "Fresh world download published",
  interrupted: "The previous attempt was interrupted",
  failed: "The backup attempt needs attention",
};

export type AdminWorldBackup = {
  configured: boolean;
  running: boolean;
  phase: keyof typeof backupPhases;
  started_at: string | null;
  last_success: string | null;
  last_error?: string;
  message?: string;
  updated_at?: string | null;
  phase_started_at?: string | null;
  restart_at?: string | null;
  offline_started_at?: string | null;
  server_online_at?: string | null;
  server_state?: string;
  server_checked_at?: string | null;
  panel_status?: string;
  panel_backup_id?: string;
  panel_checked_at?: string | null;
  next_check_at?: string | null;
  transferred_bytes?: number;
  total_bytes?: number;
  panel_bytes?: number;
  retrying?: boolean;
  events?: { at: string; message: string }[];
};

const timestamp = (value: unknown) =>
  typeof value === "string" && Number.isFinite(Date.parse(value));
const optionalTimestamp = (value: unknown) => value == null || timestamp(value);

export function isAdminWorldBackup(value: unknown): value is AdminWorldBackup {
  if (!value || typeof value !== "object") return false;
  const data = value as Record<string, unknown>;
  return (
    typeof data.configured === "boolean" &&
    typeof data.running === "boolean" &&
    typeof data.phase === "string" &&
    Object.hasOwn(backupPhases, data.phase) &&
    ["last_error", "message", "server_state", "panel_status", "panel_backup_id"].every(
      (key) =>
        data[key] === undefined || (typeof data[key] === "string" && data[key].length <= 1500),
    ) &&
    ["started_at", "last_success"].every((key) => data[key] === null || timestamp(data[key])) &&
    [
      "updated_at",
      "phase_started_at",
      "restart_at",
      "offline_started_at",
      "server_online_at",
      "server_checked_at",
      "panel_checked_at",
      "next_check_at",
    ].every((key) => optionalTimestamp(data[key])) &&
    ["transferred_bytes", "total_bytes", "panel_bytes"].every(
      (key) =>
        data[key] === undefined || (Number.isSafeInteger(data[key]) && (data[key] as number) >= 0),
    ) &&
    (data.retrying === undefined || typeof data.retrying === "boolean") &&
    (data.events === undefined ||
      (Array.isArray(data.events) &&
        data.events.length <= 24 &&
        data.events.every(
          (event) =>
            event &&
            typeof event === "object" &&
            timestamp(event.at) &&
            typeof event.message === "string" &&
            event.message.length <= 1500,
        )))
  );
}
