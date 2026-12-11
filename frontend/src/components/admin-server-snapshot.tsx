import { useEffect, useState } from "react";
import Link from "next/link";
import { Box, Button, Flex, Grid, Heading, Text } from "@chakra-ui/react";
import { formatBytes, formatUptime, isServerStats, type ServerStats } from "@/lib/server-stats";

export default function AdminServerSnapshot() {
  const [stats, setStats] = useState<ServerStats | null>(null);
  const [error, setError] = useState(false);
  const [loading, setLoading] = useState(true);
  const [refresh, setRefresh] = useState(0);
  useEffect(() => {
    let disposed = false;
    let busy = false;
    let timer: ReturnType<typeof setTimeout>;
    let controller: AbortController | undefined;
    async function load() {
      if (disposed || busy) return;
      if (document.hidden) {
        timer = setTimeout(load, 30000);
        return;
      }
      busy = true;
      setLoading(true);
      controller = new AbortController();
      const timeout = setTimeout(() => controller?.abort(), 15000);
      try {
        const response = await fetch("/api/server/stats", {
          cache: "no-store",
          signal: controller.signal,
        });
        const data: unknown = await response.json();
        if (!response.ok || !isServerStats(data)) throw new Error("Unavailable");
        if (!disposed) {
          setStats(data);
          setError(false);
        }
      } catch {
        if (!disposed) setError(true);
      } finally {
        clearTimeout(timeout);
        busy = false;
        if (!disposed) {
          setLoading(false);
          timer = setTimeout(load, 30000);
        }
      }
    }
    function onVisible() {
      if (!document.hidden) {
        clearTimeout(timer);
        void load();
      }
    }
    void load();
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      disposed = true;
      clearTimeout(timer);
      controller?.abort();
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, [refresh]);
  const metrics = [
    ["Server state", stats?.state ?? (loading ? "Checking…" : "Unavailable")],
    ["Uptime", formatUptime(stats?.uptime_ms ?? null)],
    [
      "CPU usage",
      stats?.cpu_percent == null
        ? "Unavailable"
        : `${stats.cpu_percent.toLocaleString("en-US", { maximumFractionDigits: 1 })}%`,
    ],
    ["Memory usage", formatBytes(stats?.memory_bytes ?? null)],
    ["Disk usage", formatBytes(stats?.disk_bytes ?? null)],
    [
      "Network received / sent",
      `${formatBytes(stats?.network_rx_bytes ?? null)} / ${formatBytes(stats?.network_tx_bytes ?? null)}`,
    ],
  ];
  return (
    <Box as="section" aria-label="Current server stats">
      <Flex justify="space-between" align="center" wrap="wrap" gap={3} mb={4}>
        <Heading as="h2" fontSize="24px">
          Server snapshot
        </Heading>
        <Button
          variant="outline"
          color="inherit"
          borderColor="#ffffff40"
          disabled={loading}
          onClick={() => setRefresh((value) => value + 1)}
        >
          {loading ? "Updating…" : "Refresh stats"}
        </Button>
      </Flex>
      {error && (
        <Text role="alert" color="#ffba93" mb={4}>
          Current stats are unavailable. {stats ? "Showing the last successful reading. " : ""}
          Updates retry automatically.
        </Text>
      )}
      <Grid
        templateColumns={{
          base: "1fr",
          sm: "repeat(2, minmax(0, 1fr))",
          lg: "repeat(3, minmax(0, 1fr))",
        }}
        gap={4}
      >
        {metrics.map(([label, value]) => (
          <Box
            key={label}
            p={5}
            bg="#141414"
            border="1px solid #ffffff20"
            borderRadius="10px"
            minW={0}
          >
            <Text color="#bbbbbb" fontSize="14px" mb={3}>
              {label}
            </Text>
            <Text
              fontSize="24px"
              fontWeight="600"
              overflowWrap="anywhere"
              textTransform={label === "Server state" ? "capitalize" : undefined}
            >
              {!stats && loading ? "Loading…" : value}
            </Text>
          </Box>
        ))}
      </Grid>
      <Flex justify="space-between" wrap="wrap" gap={3} mt={4}>
        <Text role="status" color="#bbbbbb" fontSize="13px">
          {stats ? `Last reading: ${new Date(stats.updated_at).toLocaleString()} · ` : ""}Refreshes
          every 30 seconds. CPU: 100% is one core. Network totals reset on restart.
        </Text>
        <Link href="/stats" style={{ color: "#ffcc00", textDecoration: "underline" }}>
          View detailed stats →
        </Link>
      </Flex>
    </Box>
  );
}
