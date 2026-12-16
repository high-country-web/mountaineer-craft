import Head from "next/head";
import NextLink from "next/link";
import { useRouter } from "next/router";
import { useCallback, useEffect, useState } from "react";
import { Box, Button, Flex, Grid, Heading, Input, Link, Text } from "@chakra-ui/react";
import { useSession } from "@/components/auth-provider";
import {
  billingMessages,
  isBillingAccount,
  isBillingConfig,
  validBillingURL,
  type BillingAccount,
  type BillingConfig,
} from "@/lib/billing";

const panel = {
  border: "1px solid #ffffff20",
  borderRadius: "12px",
  bg: "#151515",
  p: { base: 6, md: 8 },
} as const;

export default function SupportPage() {
  const { user, loading } = useSession();
  const router = useRouter();
  const userID = user?.id;
  const routerReady = router.isReady;
  const checkout = router.query.checkout;
  const replaceRoute = router.replace;
  const [config, setConfig] = useState<BillingConfig | null>(null);
  const [account, setAccount] = useState<BillingAccount | null>(null);
  const [amount, setAmount] = useState("5");
  const [styleAmount, setStyleAmount] = useState("1.50");
  const [monthly, setMonthly] = useState(false);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [receipt, setReceipt] = useState("");
  const canUseBilling = !!config && (!config.sandbox || user?.is_admin === true);
  const paymentsReady = canUseBilling && !!config?.configured;
  const readAccount = useCallback(async () => {
    const response = await fetch("/api/billing/account", {
      cache: "no-store",
      signal: AbortSignal.timeout(15000),
    });
    const data: unknown = await response.json();
    if (!response.ok || !isBillingAccount(data))
      throw new Error("Couldn’t check your purchase history. Please try again.");
    setAccount(data);
  }, []);
  const readConfig = useCallback(async () => {
    try {
      const response = await fetch("/api/billing/config", {
        cache: "no-store",
        signal: AbortSignal.timeout(15000),
      });
      const data: unknown = await response.json();
      if (!response.ok || !isBillingConfig(data))
        throw new Error("Couldn’t load payment options. Please try again.");
      setConfig(data);
      setError("");
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Payments unavailable.");
    }
  }, []);
  useEffect(() => {
    const initial = window.setTimeout(() => void readConfig(), 0);
    return () => window.clearTimeout(initial);
  }, [readConfig]);
  useEffect(() => {
    const initial = window.setTimeout(() => {
      setAccount(null);
      if (userID && canUseBilling) void readAccount().catch((failure) => setError(failure.message));
    }, 0);
    return () => window.clearTimeout(initial);
  }, [userID, canUseBilling, readAccount]);
  const sessionID = typeof router.query.session_id === "string" ? router.query.session_id : "";
  useEffect(() => {
    if (!canUseBilling) {
      const reset = window.setTimeout(() => setReceipt(""), 0);
      return () => window.clearTimeout(reset);
    }
    if (!routerReady || !userID || checkout !== "success" || !sessionID) return;
    let active = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const controller = new AbortController();
    async function verify(attempt: number) {
      try {
        const response = await fetch(
          `/api/billing/status?session_id=${encodeURIComponent(sessionID)}`,
          { cache: "no-store", signal: controller.signal },
        );
        const data = await response.json();
        if (!active) return;
        if (!response.ok)
          throw new Error(
            "We couldn’t verify this checkout yet. Refresh to try again; don’t pay again.",
          );
        if (data.status === "paid") {
          if (data.kind === "style") {
            await replaceRoute("/me#name-style");
            return;
          }
          if (data.kind === "downloads") {
            await replaceRoute("/me/downloads");
            return;
          }
          setReceipt("Payment verified. Thank you for supporting Mountaineer Craft!");
          void readAccount().catch(() => {});
        } else if (data.status === "reversed")
          setReceipt("This payment was refunded or disputed. It does not grant purchase benefits.");
        else if (data.status === "expired")
          setReceipt("This checkout expired without a completed payment.");
        else if (attempt < 8) timer = setTimeout(() => void verify(attempt + 1), 3000);
        else setReceipt("Your payment is still pending. Refresh later to check; don’t pay again.");
      } catch (failure) {
        if (active)
          setReceipt(
            failure instanceof Error ? failure.message : "Payment verification is unavailable.",
          );
      }
    }
    timer = setTimeout(() => {
      setReceipt("Verifying your payment with Stripe…");
      void verify(0);
    }, 0);
    return () => {
      active = false;
      controller.abort();
      if (timer) clearTimeout(timer);
    };
  }, [routerReady, checkout, sessionID, userID, canUseBilling, readAccount, replaceRoute]);

  async function openStripe(kind: "downloads" | "donation" | "portal" | "style") {
    setError("");
    if (!canUseBilling) {
      setError("Payments are coming soon.");
      return;
    }
    if (!user) {
      await router.push(`/login?next=${encodeURIComponent(router.asPath)}`);
      return;
    }
    let cents = 0;
    if (kind === "style") {
      cents = Math.round(Number(styleAmount) * 100);
      if (!/^\d+(\.\d{1,2})?$/.test(styleAmount) || cents < 150 || cents > 100000) {
        setError("Enter $1.50 to $1,000 for your custom name.");
        return;
      }
    }
    if (kind === "donation") {
      if (!/^\d+(\.\d{1,2})?$/.test(amount)) {
        setError(billingMessages.invalid_checkout);
        return;
      }
      cents = Math.round(Number(amount) * 100);
      if (!Number.isSafeInteger(cents) || cents < 100 || cents > 100000) {
        setError(billingMessages.invalid_checkout);
        return;
      }
    }
    setBusy(kind);
    try {
      const response = await fetch(`/api/billing/${kind === "portal" ? "portal" : "checkout"}`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(
          kind === "portal"
            ? {}
            : {
                kind,
                amount_cents: cents,
                monthly: kind === "donation" && monthly,
                request_id: crypto.randomUUID(),
              },
        ),
        signal: AbortSignal.timeout(45000),
      });
      const data = await response.json();
      if (!response.ok)
        throw new Error(
          billingMessages[data.error] || "Checkout is unavailable. Please try again.",
        );
      if (
        !validBillingURL(data.url, kind === "portal" ? "billing.stripe.com" : "checkout.stripe.com")
      )
        throw new Error("The checkout link was invalid.");
      window.location.assign(data.url);
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Checkout unavailable.");
    } finally {
      setBusy("");
    }
  }

  return (
    <Box
      as="main"
      bg="#090909"
      color="#f5f5f5"
      minH="75vh"
      fontFamily="Arial, Helvetica, sans-serif"
      px={{ base: 5, md: 10 }}
      py={{ base: 8, md: 14 }}
    >
      <Head>
        <title>Support & World Downloads — Mountaineer Craft</title>
        <meta
          name="description"
          content="Support Mountaineer Craft with a one-time or monthly donation, and learn about world downloads."
        />
      </Head>
      <Box maxW="1100px" mx="auto">
        <Text color="#ffcc00" fontSize="14px" fontWeight="700" letterSpacing="2px" mb={3}>
          KEEP THE ADVENTURE GOING
        </Text>
        <Heading as="h1" fontSize={{ base: "34px", md: "46px" }} fontWeight="500" mb={4}>
          A little support. More possibilities.
        </Heading>
        <Text color="#bbbbbb" fontSize="16px" lineHeight="1.8" maxW="720px" mb={8}>
          Help keep Mountaineer Craft running, or take a piece of the adventure home. Your Discord
          account keeps your purchases connected to you. If Stripe has no billing email on file, we
          share your verified Discord email with Stripe to fill it in at checkout.
        </Text>
        {config?.sandbox && canUseBilling && (
          <Box {...panel} mb={5} borderColor="#ffcc0055">
            <Text color="#ffcc00" fontWeight="600">
              Sandbox checkout
            </Text>
            <Text mt={2}>Admin-only test checkout. No real money is collected.</Text>
          </Box>
        )}
        {config && (!config.configured || !canUseBilling) && (
          <Text role="status" color="#bbbbbb" mb={5}>
            Payments are being set up. Checkout will open once everything is ready.
          </Text>
        )}
        {error && (
          <Text role="alert" color="#ffba93" mb={5}>
            {error}
          </Text>
        )}
        {receipt && (
          <Box {...panel} role="status" aria-live="polite" mb={5}>
            <Text>{receipt}</Text>
          </Box>
        )}
        {router.query.checkout === "cancelled" && (
          <Text role="status" mb={5}>
            Checkout was cancelled. You can return whenever you’re ready.
          </Text>
        )}
        {router.query.checkout === "success" && !user && !loading && (
          <Text mb={5}>
            Sign in with the Discord account used for checkout to verify your payment.
          </Text>
        )}
        <Grid templateColumns={{ base: "1fr", md: "1fr 1fr" }} gap={6}>
          <Box {...panel}>
            <Text color="#ffcc00" fontSize="14px" mb={3}>
              ONE PURCHASE, ALL WORLDS
            </Text>
            <Heading as="h2" fontSize="26px" mb={4}>
              World downloads
            </Heading>
            <Text fontSize="38px" fontWeight="600">
              $5{" "}
              <Text as="span" fontSize="16px" color="#bbbbbb" fontWeight="400">
                USD · one time
              </Text>
            </Text>
            <Text color="#bbbbbb" lineHeight="1.8" my={5}>
              One payment unlocks your world library, with archive sizes, last updated dates, and
              release details. Published world ZIPs can be downloaded from your library.
            </Text>
            {canUseBilling && user && account?.downloads_unlocked ? (
              <Button asChild w="full" bg="#ffcc00" color="#111">
                <NextLink href="/me/downloads" prefetch={false}>
                  Open your world library
                </NextLink>
              </Button>
            ) : (
              <Button
                w="full"
                bg="#ffcc00"
                color="#111"
                _hover={{ bg: "#efbd00" }}
                disabled={
                  !paymentsReady ||
                  !config?.downloads_checkout_enabled ||
                  !!busy ||
                  loading ||
                  (!!user && !account)
                }
                onClick={() => void openStripe("downloads")}
              >
                {busy === "downloads"
                  ? "Opening checkout…"
                  : paymentsReady && config?.downloads_checkout_enabled
                    ? config.sandbox
                      ? user
                        ? "Test $5 download checkout"
                        : "Sign in to test checkout"
                      : user
                        ? "Unlock downloads for $5"
                        : "Sign in to buy downloads"
                    : "Downloads coming soon"}
              </Button>
            )}
          </Box>
          <Box {...panel}>
            <Text color="#ffcc00" fontSize="14px" mb={3}>
              SUPPORT THE SERVER
            </Text>
            <Heading as="h2" fontSize="26px" mb={4}>
              Give a little, build a lot.
            </Heading>
            <Text color="#bbbbbb" lineHeight="1.8" mb={5}>
              Choose an amount that works for you. Donations support the server and are separate
              from world download purchases.
            </Text>
            <Box asChild display="block" mb={2}>
              <label htmlFor="donation-amount">Donation amount (USD)</label>
            </Box>
            <Input
              id="donation-amount"
              inputMode="decimal"
              value={amount}
              disabled={!paymentsReady || !!busy}
              onChange={(event) => setAmount(event.target.value)}
              bg="#090909"
              color="inherit"
              borderColor="#ffffff40"
              fontSize="18px"
              aria-describedby="donation-limits"
            />
            <Text id="donation-limits" fontSize="14px" color="#bbbbbb" mt={2}>
              $1–$1,000 USD
            </Text>
            <Flex as="fieldset" border="0" p={0} gap={3} my={5}>
              <Box as="legend" srOnly>
                Donation frequency
              </Box>
              {[false, true].map((recurring) => (
                <Button
                  key={String(recurring)}
                  flex={1}
                  variant="outline"
                  aria-pressed={monthly === recurring}
                  disabled={!paymentsReady || !!busy}
                  color={monthly === recurring ? "#ffcc00" : "#cccccc"}
                  borderColor={monthly === recurring ? "#ffcc00" : "#ffffff40"}
                  onClick={() => setMonthly(recurring)}
                >
                  {recurring ? "Monthly" : "One time"}
                </Button>
              ))}
            </Flex>
            {monthly && (
              <Text color="#bbbbbb" lineHeight="1.7" mb={5}>
                Your chosen amount is charged every month until you cancel. You can manage or cancel
                your donation through billing settings.
              </Text>
            )}
            <Button
              w="full"
              bg="#ffcc00"
              color="#111"
              _hover={{ bg: "#efbd00" }}
              disabled={!paymentsReady || !!busy || loading}
              onClick={() => void openStripe("donation")}
            >
              {!canUseBilling
                ? "Donations coming soon"
                : busy === "donation"
                  ? "Opening checkout…"
                  : user
                    ? monthly
                      ? "Continue with monthly donation"
                      : "Continue with donation"
                    : "Sign in to donate"}
            </Button>
          </Box>
        </Grid>
        {config?.styles_enabled && canUseBilling && (
          <Box {...panel} mt={6} id="custom-name">
            <Text color="#ffcc00" fontSize="14px">
              CUSTOM NAMES · THREE SELECTIONS
            </Text>
            <Heading mt={3} mb={3}>
              Choose your tag, nickname and color
            </Heading>
            <Text color="#bbb">
              Pay $1.50 USD or more once. Each approved design counts as one selection, including
              your first. Your last design stays when you run out. Buy again for three more. Link
              Minecraft before checkout.
            </Text>
            <Text my={4}>
              Staff review changes for Minecraft and your website profile. No rank or permissions
              are included.
            </Text>
            <Flex gap={3} wrap="wrap" align="center">
              <label htmlFor="style-price">Amount (USD)</label>
              <Input
                id="style-price"
                w="120px"
                inputMode="decimal"
                value={styleAmount}
                onChange={(e) => setStyleAmount(e.target.value)}
              />
              <Button
                bg="#ffcc00"
                color="#111"
                disabled={!paymentsReady || !!busy || loading}
                onClick={() => void openStripe("style")}
              >
                {busy === "style"
                  ? "Opening checkout…"
                  : user
                    ? "Buy 3 selections"
                    : "Sign in to buy"}
              </Button>
              <NextLink href="/me#name-style">Preview your name →</NextLink>
            </Flex>
          </Box>
        )}
        <Flex wrap="wrap" gap={5} align="center" mt={7}>
          {canUseBilling && user && account?.has_customer && (
            <Button
              variant="outline"
              color="inherit"
              borderColor="#ffffff40"
              disabled={!!busy || !config?.configured}
              onClick={() => void openStripe("portal")}
            >
              {busy === "portal" ? "Opening…" : "Manage billing & monthly donations"}
            </Button>
          )}
          <Link asChild color="#bbbbbb">
            <NextLink href="/me" prefetch={false}>
              Your account
            </NextLink>
          </Link>
          {!config && (
            <Button variant="plain" color="#ffcc00" onClick={() => void readConfig()}>
              Retry payment options
            </Button>
          )}
        </Flex>
      </Box>
    </Box>
  );
}
