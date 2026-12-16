export type BillingConfig = {
  configured: boolean;
  sandbox: boolean;
  downloads_ready: boolean;
  downloads_checkout_enabled: boolean;
};
export type BillingAccount = { downloads_unlocked: boolean; has_customer: boolean };

export function validBillingURL(value: unknown, host: string): value is string {
  if (typeof value !== "string") return false;
  try {
    const url = new URL(value);
    return url.protocol === "https:" && url.host === host && !url.username && !url.password;
  } catch {
    return false;
  }
}

export function isBillingConfig(value: unknown): value is BillingConfig {
  if (!value || typeof value !== "object") return false;
  return ["configured", "sandbox", "downloads_ready", "downloads_checkout_enabled"].every(
    (key) => typeof (value as Record<string, unknown>)[key] === "boolean",
  );
}

export function isBillingAccount(value: unknown): value is BillingAccount {
  return (
    !!value &&
    typeof value === "object" &&
    typeof (value as BillingAccount).downloads_unlocked === "boolean" &&
    typeof (value as BillingAccount).has_customer === "boolean"
  );
}

export const billingMessages: Record<string, string> = {
  sandbox_admin_required: "Payments are coming soon. Test checkout is limited to administrators.",
  billing_not_configured: "Payments are still being set up. Please check back soon.",
  invalid_checkout: "Enter a donation between $1 and $1,000, using up to two decimal places.",
  downloads_unavailable: "World downloads are temporarily unavailable. Please try again later.",
  downloads_coming_soon: "World downloads are coming soon. Purchases are not open yet.",
  already_unlocked: "Your account already has download access.",
  checkout_rate_limited: "Please wait a few seconds before trying checkout again.",
  access_required: "Sign in with your Discord server account to continue.",
  portal_unavailable: "The billing portal is unavailable. Please try again later.",
};
