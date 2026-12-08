import { useEffect, useState } from "react";
import { Box, Button, Heading, Text } from "@chakra-ui/react";
import { isWorldBackupRequest, type WorldBackupRequest } from "@/lib/world-backup-request";

export default function WorldBackupRequestCard() {
  const [status, setStatus] = useState<WorldBackupRequest | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");
  const [now, setNow] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    async function load() {
      try {
        const response = await fetch("/api/account/world-backup-request", {
          cache: "no-store",
          signal: controller.signal,
        });
        const data: unknown = await response.json();
        if (!response.ok || !isWorldBackupRequest(data)) throw new Error();
        if (!controller.signal.aborted) {
          setStatus(data);
          setNow(Date.now());
        }
      } catch {
        if (!controller.signal.aborted)
          setError("Backup request status is unavailable. Try again shortly.");
      }
    }
    void load();
    const timer = window.setInterval(() => setNow(Date.now()), 10000);
    return () => {
      controller.abort();
      window.clearInterval(timer);
    };
  }, []);

  async function request() {
    setBusy(true);
    setError("");
    setMessage("");
    try {
      const response = await fetch("/api/account/world-backup-request", {
        method: "POST",
        signal: AbortSignal.timeout(20000),
      });
      const data: unknown = await response.json();
      if (response.status === 401 || response.status === 403)
        throw new Error("Sign in with your Discord server account to request an update.");
      if (response.status === 429 && isWorldBackupRequest(data)) {
        setStatus(data);
        setNow(Date.now());
        return;
      }
      if (!response.ok || !isWorldBackupRequest(data))
        throw new Error(
          "We couldn’t confirm delivery to Discord. Please wait a minute before trying again.",
        );
      setStatus(data);
      setNow(Date.now());
      setMessage(
        "Your request was sent to the admins in Discord. They’ll choose when to create the next world download.",
      );
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Couldn’t send your request.");
    } finally {
      setBusy(false);
    }
  }
  const coolingDown = !!status?.next_request_at && now < Date.parse(status.next_request_at);
  return (
    <Box
      bg="#151515"
      border="1px solid #ffffff20"
      borderRadius="12px"
      p={{ base: 6, md: 8 }}
      mb={6}
    >
      <Heading as="h2" fontSize="24px" mb={3}>
        Want a more recent world?
      </Heading>
      <Text color="#bbbbbb" lineHeight="1.8" mb={4}>
        Ask the admins for an updated world download. Your request sends a Discord notification; an
        admin will schedule the backup.
      </Text>
      <Button
        onClick={() => void request()}
        disabled={busy || status?.configured === false || coolingDown}
        bg="#ffcc00"
        color="#111"
        mb={3}
      >
        {busy ? "Sending request…" : "Request updated world download"}
      </Button>
      <Box role="status" aria-live="polite">
        {message && (
          <Text color="#ffcc00" mb={2}>
            {message}
          </Text>
        )}
        {status?.configured === false && (
          <Text color="#bbbbbb">Backup requests are temporarily unavailable.</Text>
        )}
        {coolingDown && (
          <Text color="#bbbbbb">
            {status?.cooldown === "user"
              ? "You’ve recently requested an update."
              : "Another member recently requested an update."}{" "}
            Another request can be sent after {new Date(status!.next_request_at!).toLocaleString()}.
          </Text>
        )}
      </Box>
      {error && (
        <Text role="alert" color="#ffba93">
          {error}
        </Text>
      )}
      <Text color="#999999" fontSize="13px" mt={2}>
        One request per account per day. Requests never automatically restart Minecraft.
      </Text>
    </Box>
  );
}
