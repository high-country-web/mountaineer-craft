import { createWriteStream } from "node:fs";
import { PassThrough, Transform, type Readable } from "node:stream";
import { pipeline } from "node:stream/promises";
import { createGunzip } from "node:zlib";
import tar from "tar-stream";
import { ZipFile } from "yazl";

export function byteLimit(max: number): Transform {
  let bytes = 0;
  return new Transform({
    transform(chunk, _encoding, callback) {
      bytes += chunk.length;
      callback(bytes > max ? new Error("Archive exceeds configured byte limit") : null, chunk);
    },
  });
}

// Never extract the tar onto disk. Only regular files inside approved world roots
// reach the ZIP; server plugins, configuration and links cannot be published.
export async function worldZip(
  source: Readable,
  destination: string,
  folders: string[],
  maxBytes: number,
  signal: AbortSignal,
): Promise<void> {
  const extract = tar.extract();
  const zip = new ZipFile();
  // yazl creates a native PassThrough, but its declarations expose only the
  // legacy NodeJS.ReadableStream interface. Use its concrete Node stream type
  // so pipeline overloads agree across TypeScript/Node declaration versions.
  const zipOutput = zip.outputStream as Readable;
  const counts = new Map(folders.map((folder) => [folder, 0]));
  const names = new Set<string>();
  let levelDat = false;
  zip.on("error", (error) => extract.destroy(error));
  extract.on("entry", (header, stream, next) => {
    try {
      const name = header.name.replace(/^(\.\/)+/, "").replace(/\/$/, "");
      if (!name || name === ".") {
        stream.resume();
      } else {
        if (
          name.startsWith("/") ||
          /[\\\x00-\x1f:]/.test(name) ||
          name.split("/").some((part) => part === ".." || part === "." || !part)
        )
          throw new Error("Unsafe path in backup");
        const root = name.split("/")[0];
        if (
          counts.has(root) &&
          header.type === "file" &&
          name.includes("/") &&
          !name.endsWith("/session.lock")
        ) {
          if (names.has(name)) throw new Error("Duplicate path in backup");
          if (names.size >= 1000000) throw new Error("Too many world files");
          names.add(name);
          counts.set(root, counts.get(root)! + 1);
          if (name === `${folders[0]}/level.dat` && (header.size ?? 0) > 0) levelDat = true;
          const bridge = new PassThrough();
          stream.pipe(bridge);
          zip.addReadStream(bridge, name, {
            size: header.size,
            mtime: header.mtime,
            mode: 0o100644,
            compressionLevel: 1,
          });
        } else stream.resume();
      }
      stream.on("end", next);
      stream.on("error", (error) => extract.destroy(error));
    } catch (error) {
      stream.resume();
      extract.destroy(error as Error);
    }
  });
  const output = pipeline(
    zipOutput,
    byteLimit(maxBytes),
    createWriteStream(destination, { flags: "wx", mode: 0o600 }),
    { signal },
  );
  const input = pipeline(
    source,
    byteLimit(maxBytes),
    createGunzip(),
    byteLimit(maxBytes),
    extract,
    { signal },
  ).then(() => {
    if (!levelDat || [...counts.values()].some((count) => count === 0))
      throw new Error("Backup is missing configured world data or primary level.dat");
    zip.end();
  });
  try {
    await Promise.all([input, output]);
  } catch (error) {
    extract.destroy(error as Error);
    zipOutput.destroy(error as Error);
    source.destroy(error as Error);
    await Promise.allSettled([input, output]);
    throw error;
  }
}
