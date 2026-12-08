import Head from "next/head";
import WorldBackupRequestCard from "@/components/world-backup-request";
import NextLink from "next/link";
import { useCallback, useEffect, useState } from "react";
import { Box, Button, Flex, Grid, Heading, Link, Spinner, Text } from "@chakra-ui/react";
import { LuFolderArchive } from "react-icons/lu";
import { archiveSize, isWorldLibrary, type WorldLibrary } from "@/lib/world-downloads";

export default function WorldDownloadsPage() {
  const [library, setLibrary] = useState<WorldLibrary | null>(null);
  const [error, setError] = useState("");
  const [locked, setLocked] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [downloading, setDownloading] = useState<string | null>(null);
  const [downloadError, setDownloadError] = useState("");
  const load = useCallback(async (signal?: AbortSignal) => {
    const controller = new AbortController();
    const cancel = () => controller.abort();
    const timeout = setTimeout(cancel, 35000);
    signal?.addEventListener("abort", cancel, { once: true });
    if (signal?.aborted) cancel();
    try {
      const response = await fetch("/api/billing/downloads", {
        cache: "no-store",
        signal: controller.signal,
      });
      const data: unknown = await response.json();
      if (signal?.aborted) return;
      if (!response.ok) {
        setLibrary(null);
        if (
          response.status === 403 &&
          data &&
          typeof data === "object" &&
          "error" in data &&
          data.error === "purchase_required"
        ) {
          setLocked(true);
          setError("");
          return;
        }
        throw new Error("We couldn’t load your world library. Please try again.");
      }
      if (!isWorldLibrary(data))
        throw new Error("The archive details are unavailable. Please try again.");
      setLibrary(data);
      setLocked(false);
      setError("");
    } catch (failure) {
      if (!signal?.aborted)
        setError(failure instanceof Error ? failure.message : "Your world library is unavailable.");
    } finally {
      clearTimeout(timeout);
      signal?.removeEventListener("abort", cancel);
    }
  }, []);
  useEffect(() => {
    const controller = new AbortController();
    void Promise.resolve().then(() => load(controller.signal));
    return () => controller.abort();
  }, [load]);

  async function refresh() {
    setRefreshing(true);
    await load();
    setRefreshing(false);
  }

  async function download(key: string) {
    setDownloading(key);
    setDownloadError("");
    try {
      const response = await fetch("/api/billing/download", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ key }),
        cache: "no-store",
        signal: AbortSignal.timeout(25000),
      });
      const data = await response.json();
      if (!response.ok || typeof data?.url !== "string") throw new Error("Download unavailable");
      const url = new URL(data.url);
      if (
        url.protocol !== "https:" ||
        !/^[a-f0-9]{32}\.r2\.cloudflarestorage\.com$/i.test(url.hostname) ||
        url.username ||
        url.password ||
        url.port
      )
        throw new Error("Invalid download link");
      window.location.assign(url.toString());
    } catch {
      setDownloadError("We couldn’t start your download. Refresh the library and try again.");
    } finally {
      setDownloading(null);
    }
  }

  return (
    <Box
      as="main"
      minH="calc(100dvh - 94px)"
      bg="#090909"
      color="#f5f5f5"
      px={{ base: 5, md: 10 }}
      py={{ base: 8, md: 14 }}
    >
      <Head>
        <title>Your World Library — Mountaineer Craft</title>
        <meta name="robots" content="noindex, nofollow" />
        <meta name="referrer" content="no-referrer" />
      </Head>
      <Box maxW="1100px" mx="auto">
        <Flex gap={5} mb={8}>
          <Link asChild color="#bbbbbb">
            <NextLink href="/me" prefetch={false}>
              Your profile
            </NextLink>
          </Link>
          <Link asChild color="#bbbbbb">
            <NextLink href="/support">Support the server</NextLink>
          </Link>
        </Flex>
        <Text color="#ffcc00" fontSize="14px" fontWeight="700" letterSpacing="2px" mb={3}>
          TAKE THE ADVENTURE HOME
        </Text>
        <Flex justify="space-between" align="center" wrap="wrap" gap={5} mb={5}>
          <Heading as="h1" fontSize={{ base: "34px", md: "46px" }} fontWeight="500">
            Your world library
          </Heading>
          <Button
            variant="outline"
            color="inherit"
            borderColor="#ffffff40"
            disabled={refreshing}
            onClick={() => void refresh()}
          >
            {refreshing ? "Refreshing…" : "Refresh library"}
          </Button>
        </Flex>
        <Text color="#bbbbbb" lineHeight="1.8" mb={8}>
          Download a ZIP of the world to keep exploring. See file sizes and the date of each
          successful update below.
        </Text>
        {library?.sandbox && (
          <Box border="1px solid #ffcc0055" borderRadius="12px" p={5} mb={6}>
            <Text color="#ffcc00" fontWeight="600">
              Sandbox library
            </Text>
            <Text color="#bbbbbb" mt={2}>
              This access comes from a test purchase. No real payment was collected.
            </Text>
          </Box>
        )}
        <WorldBackupRequestCard />
        {error && (
          <Box role="alert" mb={6}>
            <Text color="#ffba93">{error}</Text>
            <Button
              mt={3}
              variant="outline"
              color="inherit"
              disabled={refreshing}
              onClick={() => void refresh()}
            >
              Try again
            </Button>
          </Box>
        )}
        {downloadError && (
          <Text role="alert" color="#ffba93" mb={6}>
            {downloadError}
          </Text>
        )}
        {locked ? (
          <Box bg="#151515" border="1px solid #ffffff20" borderRadius="12px" p={{ base: 6, md: 8 }}>
            <Heading as="h2" fontSize="24px" mb={3}>
              Unlock all world downloads
            </Heading>
            <Text color="#bbbbbb" lineHeight="1.8" mb={5}>
              The world library is included with the one-time $5 world download purchase. Sign in
              with the Discord account used at checkout to access your archives.
            </Text>
            <Button asChild bg="#ffcc00" color="#111">
              <NextLink href="/support">View world download access</NextLink>
            </Button>
          </Box>
        ) : !library && !error ? (
          <Flex role="status" gap={3} align="center">
            <Spinner color="#ffcc00" />
            <Text>Loading your world library…</Text>
          </Flex>
        ) : (
          library && (
            <>
              <Flex wrap="wrap" gap={6} mb={6} color="#bbbbbb">
                <Text color="#ffcc00">Download access unlocked</Text>
                <Text>
                  {library.archives.length} {library.archives.length === 1 ? "archive" : "archives"}
                </Text>
                <Text>
                  {archiveSize(
                    library.archives.reduce((sum, archive) => sum + archive.size_bytes, 0),
                  )}{" "}
                  total
                </Text>
              </Flex>
              {library.archives.length === 0 ? (
                <Box
                  bg="#151515"
                  border="1px solid #ffffff20"
                  borderRadius="12px"
                  p={{ base: 6, md: 8 }}
                >
                  <LuFolderArchive size={32} color="#ffcc00" />
                  <Heading as="h2" fontSize="24px" mt={5} mb={3}>
                    Your library is ready for its first world
                  </Heading>
                  <Text color="#bbbbbb" lineHeight="1.8">
                    Your access is saved to your Discord account. World archives will appear here
                    when they’re available, along with their file sizes and last updated dates.
                  </Text>
                </Box>
              ) : (
                <Grid templateColumns={{ base: "1fr", md: "1fr 1fr" }} gap={6}>
                  {library.archives.map((archive) => (
                    <Box
                      key={archive.key}
                      bg="#151515"
                      border="1px solid #ffffff20"
                      borderRadius="12px"
                      p={{ base: 6, md: 8 }}
                    >
                      <Flex align="center" gap={3} mb={5} color="#ffcc00">
                        <LuFolderArchive size={24} />
                        <Text fontSize="14px">WORLD ARCHIVE · ZIP</Text>
                      </Flex>
                      <Heading as="h2" fontSize="24px" overflowWrap="anywhere" mb={5}>
                        {archive.filename.replace(/\.zip$/i, "").replace(/[_-]+/g, " ")}
                      </Heading>
                      <Grid
                        as="dl"
                        templateColumns="auto 1fr"
                        columnGap={5}
                        rowGap={4}
                        fontSize="14px"
                        mb={6}
                      >
                        <Text as="dt" color="#999999">
                          Last updated
                        </Text>
                        <Text as="dd">
                          <time dateTime={archive.updated_at}>
                            {new Date(archive.updated_at).toLocaleString("en-US", {
                              dateStyle: "medium",
                              timeStyle: "short",
                              timeZone: "UTC",
                            })}{" "}
                            UTC
                          </time>
                        </Text>
                        <Text as="dt" color="#999999">
                          File size
                        </Text>
                        <Box as="dd">
                          <Text>{archiveSize(archive.size_bytes)}</Text>
                          <Text color="#999999" fontSize="13px">
                            {archive.size_bytes.toLocaleString("en-US")} bytes
                          </Text>
                        </Box>
                        <Text as="dt" color="#999999">
                          Filename
                        </Text>
                        <Text as="dd" overflowWrap="anywhere">
                          {archive.filename}
                        </Text>
                        <Text as="dt" color="#999999">
                          Folder
                        </Text>
                        <Text as="dd" overflowWrap="anywhere">
                          {archive.key.includes("/")
                            ? archive.key.slice(0, archive.key.lastIndexOf("/"))
                            : "World archives"}
                        </Text>
                      </Grid>
                      <Button
                        w="full"
                        bg="#ffcc00"
                        color="#111"
                        _hover={{ bg: "#efbd00" }}
                        disabled={downloading !== null}
                        onClick={() => void download(archive.key)}
                      >
                        {downloading === archive.key ? "Preparing download…" : "Download ZIP"}
                      </Button>
                    </Box>
                  ))}
                </Grid>
              )}
              {library.archives.length > 0 && (
                <Text fontSize="14px" color="#999999" mt={6}>
                  Sizes refer to the ZIP files; allow extra disk space to extract them. Archive
                  times are shown in UTC.
                </Text>
              )}
            </>
          )
        )}
      </Box>
    </Box>
  );
}
