import { isServerStats, type ServerStats } from "./server-stats";

export type StorageScan = {
  state: "idle" | "running" | "complete" | "partial";
  started_at: string | null;
  updated_at: string | null;
  finished_at: string | null;
  next_scan_at: string | null;
  directories: number;
  pending: number;
  failed: number;
  skipped: number;
  bytes: number;
  categories: { name: string; bytes: number; files: number }[];
  issue: string;
};

export type AdminStorage = { stats: ServerStats | null; scan: StorageScan };

const count = (n: unknown) => Number.isSafeInteger(n) && (n as number) >= 0;
export function isStorageScan(value: unknown): value is StorageScan {
  if (!value || typeof value !== "object") return false;
  const s = value as Record<string, unknown>;
  return (
    ["idle", "running", "complete", "partial"].includes(s.state as string) &&
    ["started_at", "updated_at", "finished_at", "next_scan_at"].every(
      (key) =>
        s[key] === null ||
        (typeof s[key] === "string" && Number.isFinite(Date.parse(s[key] as string))),
    ) &&
    ["directories", "pending", "failed", "skipped", "bytes"].every((key) => count(s[key])) &&
    typeof s.issue === "string" &&
    s.issue.length <= 200 &&
    Array.isArray(s.categories) &&
    s.categories.length <= 12 &&
    s.categories.every(
      (category) =>
        category &&
        typeof category.name === "string" &&
        category.name.length <= 60 &&
        count(category.bytes) &&
        count(category.files),
    )
  );
}

export function isAdminStorage(value: unknown): value is AdminStorage {
  if (!value || typeof value !== "object") return false;
  const report = value as AdminStorage;
  return (report.stats === null || isServerStats(report.stats)) && isStorageScan(report.scan);
}
