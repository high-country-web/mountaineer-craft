export type WorldArchive = {
  key: string;
  filename: string;
  size_bytes: number;
  updated_at: string;
};

export type WorldLibrary = { configured: boolean; sandbox: boolean; archives: WorldArchive[] };

export function isWorldLibrary(value: unknown): value is WorldLibrary {
  if (!value || typeof value !== "object") return false;
  const library = value as WorldLibrary;
  return (
    typeof library.configured === "boolean" &&
    typeof library.sandbox === "boolean" &&
    Array.isArray(library.archives) &&
    library.archives.every(
      (archive) =>
        archive &&
        typeof archive.key === "string" &&
        typeof archive.filename === "string" &&
        Number.isSafeInteger(archive.size_bytes) &&
        archive.size_bytes > 0 &&
        typeof archive.updated_at === "string" &&
        Number.isFinite(Date.parse(archive.updated_at)),
    )
  );
}

export function archiveSize(bytes: number): string {
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  const unit = Math.min(
    Math.floor(Math.log(Math.max(bytes, 1)) / Math.log(1024)),
    units.length - 1,
  );
  return `${new Intl.NumberFormat("en-US", { maximumFractionDigits: unit ? 2 : 0 }).format(bytes / 1024 ** unit)} ${units[unit]}`;
}
