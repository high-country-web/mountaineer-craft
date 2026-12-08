import Head from "next/head";
import AdminWorldBackupCard from "@/components/admin-world-backup";
import AdminUsersCard from "@/components/admin-users";
import type { GetServerSideProps } from "next";
import { useCallback, useEffect, useState } from "react";
import { Box, Button, Flex, Grid, Heading, Text } from "@chakra-ui/react";
import { useSession } from "@/components/auth-provider";
import { formatBytes } from "@/lib/server-stats";
import { isAdminStorage, isStorageScan, type AdminStorage } from "@/lib/admin-storage";
import { fetchMemberSession, readCookie, SESSION_COOKIE } from "@/lib/auth-server";

const card = {
  p: { base: 5, md: 7 },
  border: "1px solid #ffffff20",
  borderRadius: "10px",
  bg: "#141414",
} as const;

export default function AdminPage() {
  const { user } = useSession();
  const [data, setData] = useState<AdminStorage | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [now, setNow] = useState(0);
  const load = useCallback(async () => {
    try {
      const response = await fetch("/api/admin/storage", {
        cache: "no-store",
        signal: AbortSignal.timeout(20000),
      });
      if (response.status === 401 || response.status === 403) {
        setData(null);
        throw new Error(
          "Admin access is required. Sign in again with your authorized Discord account.",
        );
      }
      if (!response.ok)
        throw new Error("Storage information is unavailable. Try refreshing again.");
      const report: unknown = await response.json();
      if (!isAdminStorage(report)) throw new Error("Storage information is unavailable.");
      setData(report);
      setError("");
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Storage information is unavailable.");
    }
  }, []);

  useEffect(() => {
    const initial = window.setTimeout(() => {
      if (!user?.is_admin) setData(null);
      else void load();
    }, 0);
    return () => window.clearTimeout(initial);
  }, [user?.is_admin, load]);
  useEffect(() => {
    const timer = window.setInterval(() => {
      setNow(Date.now());
      if (data?.scan.state === "running" && document.visibilityState === "visible") void load();
    }, 5000);
    const initial = window.setTimeout(() => setNow(Date.now()), 0);
    return () => {
      window.clearTimeout(initial);
      window.clearInterval(timer);
    };
  }, [data?.scan.state, load]);

  async function startScan() {
    setBusy(true);
    setError("");
    try {
      const response = await fetch("/api/admin/storage", {
        method: "POST",
        signal: AbortSignal.timeout(20000),
      });
      if (response.status === 401 || response.status === 403) {
        setData(null);
        throw new Error("Admin access is required.");
      }
      if (response.status === 409) {
        await load();
        throw new Error("A scan is already running or the five-minute cooldown is active.");
      }
      if (!response.ok)
        throw new Error(
          "Couldn’t start the scan. Check the backend’s Panel configuration and try again.",
        );
      const scan: unknown = await response.json();
      if (!isStorageScan(scan))
        throw new Error("The scan response was invalid. Refresh to check its status.");
      setData((previous) => ({ stats: previous?.stats ?? null, scan }));
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Couldn’t start the scan.");
    } finally {
      setBusy(false);
    }
  }

  const scan = data?.scan;
  const running = scan?.state === "running";
  const coolingDown = !!scan?.next_scan_at && now < Date.parse(scan.next_scan_at);
  const measured = !!scan && scan.state !== "idle";
  const partial = scan?.state !== "complete";
  return (
    <Box
      as="main"
      minH="75vh"
      bg="#090909"
      color="#f5f5f5"
      fontFamily="Arial, Helvetica, sans-serif"
      px={{ base: 5, md: 10 }}
      py={{ base: 8, md: 14 }}
    >
      <Head>
        <title>Admin — Mountaineer Craft</title>
        <meta name="robots" content="noindex, nofollow" />
      </Head>
      <Box maxW="1100px" mx="auto">
        <Text color="#ffcc00" fontSize="14px" fontWeight="700" letterSpacing="2px" mb={3}>
          SERVER ADMIN
        </Text>
        <Heading as="h1" fontSize={{ base: "32px", md: "44px" }} fontWeight="500" mb={3}>
          Server dashboard
        </Heading>
        {!user?.is_admin ? (
          <Text>Checking admin access…</Text>
        ) : (
          <>
            <AdminWorldBackupCard />
            <AdminUsersCard />
            <Heading as="h2" fontSize="26px" mb={3}>
              Storage overview
            </Heading>
            <Text color="#bbbbbb" fontSize="16px" maxW="760px" lineHeight="1.8" mb={8}>
              See what is using the server’s storage. Scans run in the background and continue if
              you leave this page.
            </Text>
            <Flex wrap="wrap" gap={3} mb={6}>
              <Button
                onClick={() => void startScan()}
                disabled={busy || running || coolingDown}
                bg="#ffcc00"
                color="#111111"
                _hover={{ bg: "#efbd00" }}
              >
                {busy ? "Starting…" : running ? "Scanning storage…" : "Scan storage"}
              </Button>
              <Button
                onClick={() => void load()}
                variant="outline"
                color="inherit"
                borderColor="#ffffff40"
              >
                Refresh readings
              </Button>
            </Flex>
            {error && (
              <Text role="alert" color="#ffba93" mb={5}>
                {error}
                {data && " Previously loaded readings may be out of date."}
              </Text>
            )}
            {coolingDown && (
              <Text color="#bbbbbb" mb={5}>
                Next scan available at {new Date(scan!.next_scan_at!).toLocaleTimeString()}.
                Readings can still be refreshed.
              </Text>
            )}
            <Grid templateColumns={{ base: "1fr", md: "1fr 1fr" }} gap={5} mb={6}>
              <Box {...card}>
                <Text color="#bbbbbb" mb={2}>
                  Panel disk usage
                </Text>
                <Text fontSize="32px" fontWeight="600">
                  {formatBytes(data?.stats?.disk_bytes ?? null)}
                </Text>
                <Text color="#bbbbbb" fontSize="14px" mt={2}>
                  {data?.stats
                    ? `Retrieved ${new Date(data.stats.updated_at).toLocaleString()}`
                    : "Waiting for the Panel resource reading."}
                </Text>
              </Box>
              <Box {...card}>
                <Text color="#bbbbbb" mb={2}>
                  {partial ? "Files measured so far" : "Measured file total"}
                </Text>
                <Text fontSize="32px" fontWeight="600">
                  {measured ? formatBytes(scan.bytes) : "Not scanned"}
                </Text>
                <Text color="#bbbbbb" fontSize="14px" mt={2}>
                  {scan?.state === "idle" || !scan
                    ? "Start a scan for a breakdown."
                    : `${scan.directories.toLocaleString()} folders checked · ${scan.pending.toLocaleString()} pending`}
                </Text>
              </Box>
            </Grid>
            <Box {...card}>
              <Flex justify="space-between" gap={3} wrap="wrap" mb={5}>
                <Heading as="h2" fontSize="22px">
                  Where the space goes
                </Heading>
                <Text color="#ffcc00">
                  {scan
                    ? {
                        idle: "Not scanned",
                        running: "Scan in progress",
                        complete: "Scan complete",
                        partial: "Partial scan",
                      }[scan.state]
                    : "Loading…"}
                </Text>
              </Flex>
              <Box role="status" aria-live="polite" color="#bbbbbb" mb={5}>
                {scan?.issue && <Text mb={2}>{scan.issue}</Text>}
                {scan && (scan.failed > 0 || scan.skipped > 0) && (
                  <Text mb={2}>
                    {scan.failed} unreadable folders · {scan.skipped} skipped links
                  </Text>
                )}
                {measured && partial && (
                  <Text>These are lower bounds. Unmeasured folders are not counted as zero.</Text>
                )}
              </Box>
              {!scan?.categories.length ? (
                <Text color="#bbbbbb">
                  {running ? "Reading the first folders…" : "No folder measurements yet."}
                </Text>
              ) : (
                scan.categories.map((category) => (
                  <Box key={category.name} py={4} borderTop="1px solid #ffffff15">
                    <Flex justify="space-between" gap={4}>
                      <Text fontWeight="600">{category.name}</Text>
                      <Text whiteSpace="nowrap">
                        {partial ? "≥ " : ""}
                        {formatBytes(category.bytes)}
                      </Text>
                    </Flex>
                    <Box h="6px" bg="#ffffff10" borderRadius="3px" my={3}>
                      <Box
                        h="full"
                        bg="#ffcc00"
                        borderRadius="3px"
                        w={`${scan.bytes ? (category.bytes / scan.bytes) * 100 : 0}%`}
                      />
                    </Box>
                    <Text color="#bbbbbb" fontSize="14px">
                      {category.files.toLocaleString()} files ·{" "}
                      {scan.bytes ? ((category.bytes / scan.bytes) * 100).toFixed(1) : "0"}% of
                      measured files
                    </Text>
                  </Box>
                ))
              )}
              {scan?.updated_at && (
                <Text color="#bbbbbb" fontSize="14px" mt={5}>
                  Scan updated {new Date(scan.updated_at).toLocaleString()}
                </Text>
              )}
            </Box>
            <Text color="#bbbbbb" lineHeight="1.8" fontSize="14px" mt={5}>
              The scan reads file sizes only. It can take several minutes and stops after 20 minutes
              or 2,000 folders. File sizes can differ from the Panel’s disk total because of
              filesystem allocation, cached readings, and files changing during a scan. Backups
              stored outside the server directory are excluded. Scan results reset when the backend
              restarts.
            </Text>
          </>
        )}
      </Box>
    </Box>
  );
}

export const getServerSideProps: GetServerSideProps = async ({ req, res }) => {
  res.setHeader("Cache-Control", "private, no-store");
  const token = readCookie(req.headers.cookie, SESSION_COOKIE);
  const redirect = (destination: string) => ({ redirect: { destination, permanent: false } });
  if (!token) return redirect("/login?next=%2Fadmin");
  try {
    const response = await fetchMemberSession(token);
    if (response.status === 401) return redirect("/login?next=%2Fadmin");
    if (response.status === 403) return redirect("/join-discord?next=%2Fadmin");
    if (!response.ok) return redirect("/access-unavailable?next=%2Fadmin");
    const member = await response.json();
    if (member.in_guild !== true || member.is_admin !== true) return redirect("/me");
    return { props: {} };
  } catch {
    return redirect("/access-unavailable?next=%2Fadmin");
  }
};
