export type BillingConfig = {
  configured: boolean;
  sandbox: boolean;
  styles_enabled?: boolean;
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
  purchase_lookup_unavailable:
    "We couldn’t check your existing download access. Please try again later.",
  checkout_limit_unavailable: "We couldn’t check the checkout cooldown. Please try again later.",
  customer_unavailable: "We couldn’t prepare your Stripe customer account. Please contact support.",
  checkout_save_failed: "We couldn’t save your checkout. Please contact support.",
  price_configuration_invalid: "The price is unavailable. Please contact support.",
  price_lookup_failed: "We couldn’t retrieve the price from Stripe. Please try again later.",
  checkout_unavailable: "We couldn’t open Stripe Checkout. Please try again later.",
  sandbox_admin_required: "Payments are coming soon. Test checkout is limited to administrators.",
  billing_not_configured: "Payments are still being set up. Please check back soon.",
  link_required: "Link your Minecraft account first. If already linked, try again shortly.",
  selections_remaining: "Use your remaining selections in My Account first.",
  invalid_checkout: "Enter a donation between $1 and $1,000, using up to two decimal places.",
  downloads_unavailable: "World downloads are temporarily unavailable. Please try again later.",
  downloads_coming_soon: "World downloads are coming soon. Purchases are not open yet.",
  already_unlocked: "Your account already has download access.",
  checkout_rate_limited: "Please wait a few seconds before trying checkout again.",
  access_required: "Sign in with your Discord server account to continue.",
  portal_unavailable: "The billing portal is unavailable. Please try again later.",
};
