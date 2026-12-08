export type WorldBackupRequest = {
  configured: boolean;
  next_request_at: string | null;
  cooldown: "none" | "user" | "recent";
};

export function isWorldBackupRequest(value: unknown): value is WorldBackupRequest {
  if (!value || typeof value !== "object") return false;
  const data = value as WorldBackupRequest;
  return (
    typeof data.configured === "boolean" &&
    ["none", "user", "recent"].includes(data.cooldown) &&
    (data.next_request_at === null ||
      (typeof data.next_request_at === "string" &&
        Number.isFinite(Date.parse(data.next_request_at))))
  );
}
