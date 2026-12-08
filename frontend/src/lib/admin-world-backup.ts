export const backupPhases = {
  idle: "Ready",
  recovering: "Checking recovery and cleaning up the previous backup",
  checking: "Checking world folders and storage",
  announcing: "Restart warnings in progress (15 minutes)",
  capturing: "Server offline · capturing world data",
  restarting: "Starting Minecraft",
  publishing: "Server online · preparing and publishing the ZIP",
  complete: "Fresh world download published",
  failed: "Backup or recovery failed. Check bot logs before trying again.",
};

export type AdminWorldBackup = {
  configured: boolean;
  running: boolean;
  phase: keyof typeof backupPhases;
  started_at: string | null;
  last_success: string | null;
};

export function isAdminWorldBackup(value: unknown): value is AdminWorldBackup {
  if (!value || typeof value !== "object") return false;
  const data = value as Record<string, unknown>;
  return (
    typeof data.configured === "boolean" &&
    typeof data.running === "boolean" &&
    typeof data.phase === "string" &&
    Object.hasOwn(backupPhases, data.phase) &&
    ["started_at", "last_success"].every(
      (key) =>
        data[key] === null ||
        (typeof data[key] === "string" && Number.isFinite(Date.parse(data[key] as string))),
    )
  );
}
