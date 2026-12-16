import type { NextApiRequest, NextApiResponse } from "next";
import { API_BASE_URL, readCookie, SESSION_COOKIE } from "@/lib/auth-server";

export default async function styles(req: NextApiRequest, res: NextApiResponse) {
  res.setHeader("Cache-Control", "private, no-store");
  if (req.method !== "GET" && req.method !== "POST") return res.status(405).end();
  if (req.method === "POST") {
    try {
      if (!req.headers.origin || new URL(req.headers.origin).host !== req.headers.host)
        return res.status(403).end();
    } catch {
      return res.status(403).end();
    }
  }
  const token = readCookie(req.headers.cookie, SESSION_COOKIE);
  if (!token) return res.status(401).end();
  const target = req.query.admin;
  if (
    target !== undefined &&
    (typeof target !== "string" || !/^(queue|[0-9]{17,20})$/.test(target))
  )
    return res.status(400).end();
  const path = target ? (target === "queue" ? "/admin" : "/admin/" + target) : "";
  try {
    const r = await fetch(API_BASE_URL + "/styles" + path, {
      method: req.method,
      headers: { Authorization: "Bearer " + token, "Content-Type": "application/json" },
      body: req.method === "POST" ? JSON.stringify(req.body) : undefined,
      cache: "no-store",
      redirect: "manual",
      signal: AbortSignal.timeout(15000),
    });
    const data = await r.json().catch(() => null);
    if (!r.ok)
      return res
        .status(r.status >= 400 ? r.status : 503)
        .json({ error: data?.error || "styles_unavailable" });
    if (!data) throw Error();
    return res.status(200).json(data);
  } catch {
    return res.status(503).json({ error: "styles_unavailable" });
  }
}
export const config = { api: { bodyParser: { sizeLimit: "2kb" } } };
