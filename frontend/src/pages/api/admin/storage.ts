import type { NextApiRequest, NextApiResponse } from "next";
import { API_BASE_URL, readCookie, SESSION_COOKIE } from "@/lib/auth-server";
import { isAdminStorage, isStorageScan } from "@/lib/admin-storage";

export default async function storage(req: NextApiRequest, res: NextApiResponse) {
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
  if (!token) return res.status(401).json({ error: "unauthenticated" });
  try {
    const response = await fetch(
      `${API_BASE_URL}/admin/storage${req.method === "POST" ? "/scan" : ""}`,
      {
        method: req.method,
        headers: { Authorization: `Bearer ${token}` },
        cache: "no-store",
        redirect: "manual",
        signal: AbortSignal.timeout(15000),
      },
    );
    if ([401, 403, 409].includes(response.status))
      return res.status(response.status).json({
        error: response.status === 409 ? "scan_running_or_cooling_down" : "access_required",
      });
    if (!response.ok) throw new Error("Storage unavailable");
    const data: unknown = await response.json();
    if (req.method === "POST" ? !isStorageScan(data) : !isAdminStorage(data))
      throw new Error("Invalid storage response");
    return res.status(response.status).json(data);
  } catch {
    return res.status(503).json({ error: "storage_unavailable" });
  }
}
