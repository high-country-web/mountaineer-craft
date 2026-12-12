import { useCallback, useEffect, useState } from "react";
import { Box, Button, Flex, Heading, Text } from "@chakra-ui/react";
import { backupPhases, isAdminWorldBackup, type AdminWorldBackup } from "@/lib/admin-world-backup";

export default function AdminWorldBackupCard() {
  const [data, setData] = useState<AdminWorldBackup | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const load = useCallback(async () => {
    try {
      const response = await fetch("/api/admin/world-backup", {
        cache: "no-store",
        signal: AbortSignal.timeout(20000),
      });
      if (!response.ok)
        throw new Error(
          "World backup status is unavailable. Check the worker connection and your admin access.",
        );
      const status: unknown = await response.json();
      if (!isAdminWorldBackup(status)) throw new Error("World backup status is unavailable.");
      setData(status);
      setError("");
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "World backup status is unavailable.");
    }
  }, []);
  useEffect(() => {
    const initial = window.setTimeout(() => void load(), 0);
    const timer = window.setInterval(() => {
      if (document.visibilityState === "visible") void load();
    }, 5000);
    return () => {
      window.clearTimeout(initial);
      window.clearInterval(timer);
    };
  }, [load]);

  async function start(immediate = false) {
    setBusy(true);
    setConfirming(false);
    try {
      const response = await fetch(`/api/admin/world-backup${immediate ? "?immediate=true" : ""}`, {
        method: "POST",
        signal: AbortSignal.timeout(20000),
      });
      if (response.status === 409) {
        await load();
        throw new Error("A backup or recovery is already running. Wait for it to finish.");
      }
      if (!response.ok)
        throw new Error(
          "Couldn’t confirm that the backup started. Refresh status before trying again.",
        );
      const status: unknown = await response.json();
      if (!isAdminWorldBackup(status))
        throw new Error("Refresh status to check whether the backup started.");
      setData(status);
      setError("");
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Couldn’t start the backup.");
    } finally {
      setBusy(false);
    }
  }

  const disabled =
    busy || !data?.configured || data.running || data.phase === "recovering" || !!error;
  return (
    <Box
      p={{ base: 5, md: 7 }}
      border="1px solid #ffffff20"
      borderRadius="10px"
      bg="#141414"
      mb={8}
    >
      <Heading as="h2" fontSize="22px" mb={3}>
        World downloads
      </Heading>
      <Text color="#bbbbbb" lineHeight="1.8" mb={4}>
        Backups run only when you start them here. Member requests send a Discord notification for
        you to review; they do not start a backup. Starting a backup announces a restart, waits 15
        minutes, then takes Minecraft offline while capturing the world. You can also restart and
        back up now to skip the countdown; this immediately disconnects players. The server restarts
        before the ZIP is prepared and published. The downtime budget is capped at five minutes,
        with up to three minutes for stopping and capture and at least two reserved for startup.
        Slow captures are abandoned so recovery can start. Server or Panel failures may delay
        recovery. The latest download is replaced when publishing succeeds.
      </Text>
      <Box role="status" aria-live="polite" mb={4}>
        <Text color="#ffcc00">
          {data
            ? data.configured
              ? backupPhases[data.phase]
              : "World backups are disabled or not configured."
            : "Loading backup status…"}
        </Text>
        {data?.last_error && (
          <Text color="#ffba93" mt={2}>
            {data.last_error}
          </Text>
        )}
        {data?.started_at && (
          <Text color="#bbbbbb" mt={2}>
            Last attempt started {new Date(data.started_at).toLocaleString()}
          </Text>
        )}
        {data?.last_success && (
          <Text color="#bbbbbb" mt={2}>
            Latest published copy: {new Date(data.last_success).toLocaleString()}
          </Text>
        )}
      </Box>
      {error && (
        <Text role="alert" color="#ffba93" mb={4}>
          {error} Previously loaded status may be out of date.
        </Text>
      )}
      {confirming && !disabled ? (
        <Box mb={4}>
          <Text mb={3}>
            Create a fresh world download with a 15-minute countdown, or restart now and disconnect
            players immediately?
          </Text>
          <Flex gap={3} wrap="wrap">
            <Button onClick={() => void start()} bg="#ffcc00" color="#111111">
              Start countdown and backup
            </Button>
            <Button onClick={() => void start(true)} bg="#ffba93" color="#111111">
              Restart and back up now
            </Button>
            <Button onClick={() => setConfirming(false)} variant="outline" color="inherit">
              Cancel
            </Button>
          </Flex>
        </Box>
      ) : (
        <Button
          onClick={() => setConfirming(true)}
          disabled={disabled}
          bg="#ffcc00"
          color="#111111"
          mr={3}
        >
          {busy
            ? "Starting…"
            : data?.running
              ? "Backup in progress…"
              : "Create fresh world download"}
        </Button>
      )}
      <Button onClick={() => void load()} variant="outline" color="inherit" borderColor="#ffffff40">
        Refresh backup status
      </Button>
      <Text color="#bbbbbb" fontSize="14px" mt={4}>
        Progress updates automatically. The backup continues if you leave this page.
      </Text>
    </Box>
  );
}
