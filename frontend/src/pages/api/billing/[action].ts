import type { NextApiRequest, NextApiResponse } from "next";
import { API_BASE_URL, readCookie, SESSION_COOKIE } from "@/lib/auth-server";
import { isBillingAccount, isBillingConfig, validBillingURL } from "@/lib/billing";
import { isWorldLibrary } from "@/lib/world-downloads";

export default async function billing(req: NextApiRequest, res: NextApiResponse) {
  res.setHeader("Cache-Control", "private, no-store");
  const action = typeof req.query.action === "string" ? req.query.action : "";
  const methods: Record<string, string> = {
    config: "GET",
    account: "GET",
    downloads: "GET",
    download: "POST",
    status: "GET",
    checkout: "POST",
    portal: "POST",
  };
  if (!methods[action]) return res.status(404).end();
  if (req.method !== methods[action]) {
    res.setHeader("Allow", methods[action]);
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
  if (action !== "config" && !token) return res.status(401).json({ error: "access_required" });
  let query = "";
  if (action === "status") {
    if (
      typeof req.query.session_id !== "string" ||
      !/^cs_(test|live)_[A-Za-z0-9]+$/.test(req.query.session_id)
    )
      return res.status(400).json({ error: "invalid_session" });
    query = `?session_id=${encodeURIComponent(req.query.session_id)}`;
  }
  try {
    const response = await fetch(`${API_BASE_URL}/billing/${action}${query}`, {
      method: req.method,
      headers: {
        ...(action !== "config" ? { Authorization: `Bearer ${token}` } : {}),
        ...(req.method === "POST" ? { "Content-Type": "application/json" } : {}),
      },
      ...(req.method === "POST"
        ? {
            body: JSON.stringify(
              action === "checkout"
                ? req.body
                : action === "download"
                  ? { key: req.body?.key }
                  : {},
            ),
          }
        : {}),
      cache: "no-store",
      redirect: "manual",
      signal: AbortSignal.timeout(40000),
    });
    if (!response.ok) {
      const body = await response.json().catch(() => ({}));
      if ([401, 403].includes(response.status))
        return res.status(response.status).json({
          error: ["sandbox_admin_required", "purchase_required"].includes(body?.error)
            ? body.error
            : "access_required",
        });
      const safeErrors = [
        "purchase_lookup_unavailable",
        "checkout_limit_unavailable",
        "customer_unavailable",
        "checkout_save_failed",
        "price_configuration_invalid",
        "price_lookup_failed",
        "checkout_unavailable",
        "link_required",
        "selections_remaining",
        "invalid_checkout",
        "downloads_coming_soon",
        "already_unlocked",
        "checkout_rate_limited",
        "billing_not_configured",
        "portal_unavailable",
        "purchase_required",
        "downloads_unavailable",
        "invalid_archive",
      ];
      return res
        .status([400, 404, 409, 429, 503].includes(response.status) ? response.status : 503)
        .json({ error: safeErrors.includes(body.error) ? body.error : "billing_unavailable" });
    }
    const data: unknown = await response.json();
    if (action === "downloads" && isWorldLibrary(data)) return res.status(200).json(data);
    if (
      action === "download" &&
      data &&
      typeof data === "object" &&
      "url" in data &&
      typeof data.url === "string"
    ) {
      const url = new URL(data.url);
      if (
        url.protocol === "https:" &&
        /^[a-f0-9]{32}\.r2\.cloudflarestorage\.com$/i.test(url.hostname) &&
        !url.username &&
        !url.password &&
        !url.port
      )
        return res.status(200).json({ url: data.url });
    }
    if (action === "config" && isBillingConfig(data)) return res.status(200).json(data);
    if (action === "account" && isBillingAccount(data))
      return res
        .status(200)
        .json({ downloads_unlocked: data.downloads_unlocked, has_customer: data.has_customer });
    if (
      (action === "checkout" || action === "portal") &&
      data &&
      typeof data === "object" &&
      validBillingURL(
        (data as { url?: unknown }).url,
        action === "checkout" ? "checkout.stripe.com" : "billing.stripe.com",
      )
    )
      return res.status(200).json({ url: (data as { url: string }).url });
    if (action === "status" && data && typeof data === "object") {
      const status = data as { status: string; kind: string };
      if (
        ["paid", "pending", "expired", "reversed"].includes(status.status) &&
        ["downloads", "donation", "style"].includes(status.kind)
      )
        return res.status(200).json({ status: status.status, kind: status.kind });
    }
    throw new Error("Invalid billing response");
  } catch {
    return res.status(503).json({ error: "billing_unavailable" });
  }
}

export const config = { api: { bodyParser: { sizeLimit: "2kb" } } };
