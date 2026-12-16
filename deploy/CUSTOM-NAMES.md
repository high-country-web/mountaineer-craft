# Custom names and donation history

## Enable sales

1. In the Stripe account and mode used by the backend, create a separate Custom Name product with an active one-time USD price of $1.50. Set `STRIPE_STYLE_PRICE_ID` in Coolify to its `price_...` ID. Leave it blank to close sales. The backend uses the product behind this price for a custom one-time amount from $1.50 through $1,000. Paying extra still buys three selections.
2. Add `invoice.paid` to the existing Stripe webhook alongside the four checkout and reversal events. Use a webhook version with `parent.subscription_details.metadata` for renewal history. Keep the existing signing secret for the same destination.
3. Deploy the backend, Compose settings and frontend. The database tables are created during backend startup. Check `/billing/config` for `styles_enabled`. Verify DiscordSRV links and use sandbox mode first. Test purchases and imports stay in their own namespace. No Pterodactyl console write permission is required.
4. Test a linked member checkout at `/support#custom-name`. After payment check `/me#name-style`. Three selections should remain before the first approval. Submit a design, decline it and verify the balance stays at three. Approve a different design and verify two remain. Unlinked users must link Minecraft before checkout.

## Staff review

Open `/admin/styles`. Verify the UUID against DiscordSRV and check that the proposed tag and nickname do not impersonate staff or other players. Decline invalid or stale requests. Declines cost nothing.

For an approved request, manually edit only the personal cosmetic prefix at weight 300 in LuckPerms. Use the exact prefix displayed on the request. Keep inherited groups, contexts, other personal prefixes and higher-priority moderation nodes intact. Avoid bulk prefix replacement. Use Essentials to set the requested nickname or clear a previous custom nickname if blank. The underlying player name and UUID remain unchanged. Check chat and TAB in game before selecting **Applied in game**. The confirmation checks the DiscordSRV link again and debits one selection in the same database transaction as profile publication. If confirmation fails, refresh and reconcile the in-game state.

Selections never expire. Spending the last one leaves the design in place. Full refunds and disputes revoke the associated website benefits. Reconcile Minecraft manually after a reversal. Decline any reversed pending request before the member submits another.

## Past customers

On `/admin/users` open the buyer's verified account. Record the existing design, select the original name color first and then the tag color, and set 0–3 remaining selections. Check the preview before saving. This is a one-time import per account per billing mode. The date shown is the recording date. No Stripe transaction is created. A prefix alone does not establish a purchase.

## Donation history

The account page shows private donation records for the signed-in member. Existing paid checkout records without timestamps display as earlier donations. Monthly signups come from checkout and subsequent paid subscription cycles from matching Stripe invoice events. Earlier renewals are not automatically imported. The list is a payment history, not a net balance. Only full refunds and disputes linked through stored payment intents can be labeled as reversals. Use Stripe for complete invoice and adjustment details.
