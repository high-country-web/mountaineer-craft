import type { NextApiRequest, NextApiResponse } from "next";
import { API_BASE_URL, readCookie, SESSION_COOKIE } from "@/lib/auth-server";
import { isAdminUsers } from "@/lib/admin-users";

export default async function userDetails(req: NextApiRequest, res: NextApiResponse) {
  res.setHeader("Cache-Control", "private, no-store");
  if (req.method !== "GET") {
    res.setHeader("Allow", "GET");
    return res.status(405).end();
  }
  const id = req.query.id;
  if (typeof id !== "string" || !/^[0-9]{17,20}$/.test(id))
    return res.status(400).json({ error: "invalid_user_id" });
  const token = readCookie(req.headers.cookie, SESSION_COOKIE);
  if (!token) return res.status(401).json({ error: "unauthenticated" });
  try {
    const response = await fetch(`${API_BASE_URL}/admin/users/${id}`, {
      headers: { Authorization: `Bearer ${token}` },
      cache: "no-store",
      redirect: "manual",
      signal: AbortSignal.timeout(15000),
    });
    if ([401, 403, 404].includes(response.status))
      return res
        .status(response.status)
        .json({ error: response.status === 404 ? "user_not_found" : "access_required" });
    if (!response.ok) throw new Error("User unavailable");
    const user: unknown = await response.json();
    if (!isAdminUsers({ users: [user], total: 1, page: 0 }) || (user as { id: string }).id !== id)
      throw new Error("Invalid user");
    return res.status(200).json(user);
  } catch {
    return res.status(503).json({ error: "user_unavailable" });
  }
}
