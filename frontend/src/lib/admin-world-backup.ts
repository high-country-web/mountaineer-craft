export const backupPhases = {
  idle: "Ready",
  recovering: "Checking recovery and cleaning up the previous backup",
  checking: "Checking world folders and storage",
  announcing: "Announcing restart (15-minute countdown unless immediate restart was selected)",
  capturing: "Server offline · capturing world data",
  restarting: "Starting Minecraft",
  publishing: "Server online · preparing and publishing the ZIP",
  complete: "Fresh world download published",
  interrupted:
    "The worker restarted with an unfinished backup. Confirm Minecraft is online before trying again.",
  failed: "Backup or recovery failed. Review the error below or check the worker service logs.",
};

export type AdminWorldBackup = {
  configured: boolean;
  running: boolean;
  phase: keyof typeof backupPhases;
  started_at: string | null;
  last_success: string | null;
  last_error?: string;
};

export function isAdminWorldBackup(value: unknown): value is AdminWorldBackup {
  if (!value || typeof value !== "object") return false;
  const data = value as Record<string, unknown>;
  return (
    typeof data.configured === "boolean" &&
    typeof data.running === "boolean" &&
    typeof data.phase === "string" &&
    Object.hasOwn(backupPhases, data.phase) &&
    (data.last_error === undefined ||
      (typeof data.last_error === "string" && data.last_error.length <= 1500)) &&
    ["started_at", "last_success"].every(
      (key) =>
        data[key] === null ||
        (typeof data[key] === "string" && Number.isFinite(Date.parse(data[key] as string))),
    )
  );
}
