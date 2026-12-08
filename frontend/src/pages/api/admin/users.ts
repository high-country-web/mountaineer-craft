import type { NextApiRequest, NextApiResponse } from "next";
import { API_BASE_URL, readCookie, SESSION_COOKIE } from "@/lib/auth-server";
import { isAdminUsers } from "@/lib/admin-users";

export default async function users(req: NextApiRequest, res: NextApiResponse) {
  res.setHeader("Cache-Control", "private, no-store");
  if (req.method !== "GET") {
    res.setHeader("Allow", "GET");
    return res.status(405).end();
  }
  const page = typeof req.query.page === "string" ? req.query.page : "0";
  if (!/^\d{1,6}$/.test(page) || Number(page) > 100000)
    return res.status(400).json({ error: "invalid_page" });
  const token = readCookie(req.headers.cookie, SESSION_COOKIE);
  if (!token) return res.status(401).json({ error: "unauthenticated" });
  try {
    const response = await fetch(`${API_BASE_URL}/admin/users?page=${page}`, {
      headers: { Authorization: `Bearer ${token}` },
      cache: "no-store",
      redirect: "manual",
      signal: AbortSignal.timeout(15000),
    });
    if ([401, 403].includes(response.status))
      return res.status(response.status).json({ error: "access_required" });
    if (!response.ok) throw new Error("Users unavailable");
    const data: unknown = await response.json();
    if (!isAdminUsers(data)) throw new Error("Invalid users response");
    return res.status(200).json(data);
  } catch {
    return res.status(503).json({ error: "users_unavailable" });
  }
}
