import type { NextApiRequest, NextApiResponse } from "next";
import { API_BASE_URL, readCookie, SESSION_COOKIE } from "@/lib/auth-server";
import { isWorldBackupRequest } from "@/lib/world-backup-request";

export default async function worldBackupRequest(req: NextApiRequest, res: NextApiResponse) {
  res.setHeader("Cache-Control", "private, no-store");
  if (req.method !== "GET" && req.method !== "POST") {
    res.setHeader("Allow", "GET, POST");
    return res.status(405).end();
  }
  if (req.method === "POST") {
    try {
      if (!req.headers.origin || new URL(req.headers.origin).host !== req.headers.host)
        return res.status(403).json({ error: "invalid_origin" });
    } catch {
      return res.status(403).json({ error: "invalid_origin" });
    }
  }
  const token = readCookie(req.headers.cookie, SESSION_COOKIE);
  if (!token) return res.status(401).json({ error: "access_required" });
  try {
    const response = await fetch(`${API_BASE_URL}/me/world-backup-request`, {
      method: req.method,
      headers: { Authorization: `Bearer ${token}` },
      cache: "no-store",
      redirect: "manual",
      signal: AbortSignal.timeout(18000),
    });
    if ([401, 403].includes(response.status))
      return res.status(response.status).json({ error: "access_required" });
    const data: unknown = await response.json();
    if (response.status === 429 && data && typeof data === "object") {
      const limited = data as Record<string, unknown>;
      const status = {
        configured: true,
        next_request_at: limited.next_request_at,
        cooldown: limited.cooldown,
      };
      if (isWorldBackupRequest(status)) return res.status(429).json(status);
    }
    if (!response.ok || !isWorldBackupRequest(data)) throw new Error("Request unavailable");
    return res.status(response.status).json(data);
  } catch {
    return res.status(503).json({ error: "requests_unavailable" });
  }
}

export const config = { api: { bodyParser: { sizeLimit: "1kb" } } };
