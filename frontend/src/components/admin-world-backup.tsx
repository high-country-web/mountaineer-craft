import { useCallback, useEffect, useState } from "react";
import { Box, Button, Flex, Grid, Heading, Text } from "@chakra-ui/react";
import { backupPhases, isAdminWorldBackup, type AdminWorldBackup } from "@/lib/admin-world-backup";

const steps = [
  "Checks & countdown",
  "Short restart",
  "Panel backup",
  "Prepare ZIP",
  "Publish download",
  "Clean up",
];
const phaseStep: Partial<Record<AdminWorldBackup["phase"], number>> = {
  checking: 0,
  announcing: 0,
  stopping: 1,
  starting_backup: 1,
  capturing: 1,
  restarting: 1,
  waiting_backup: 2,
  downloading: 3,
  publishing: 3,
  uploading: 4,
  cleaning: 5,
  complete: 6,
};
const panelLabels: Record<string, string> = {
  not_started: "Not requested yet",
  requested: "Request sent",
  in_progress: "Archiving in the background",
  completed: "Archive complete",
  failed: "Panel reported a failure",
  missing: "Panel backup no longer exists",
  unknown: "Status unavailable; checking again",
};
const timeLabel = (value?: string | null) => (value ? new Date(value).toLocaleString() : "—");
function duration(start?: string | null, end?: string | null) {
  if (!start) return "—";
  const seconds = Math.max(
    0,
    Math.floor(((end ? Date.parse(end) : Date.now()) - Date.parse(start)) / 1000),
  );
  return seconds < 60 ? `${seconds}s` : `${Math.floor(seconds / 60)}m ${seconds % 60}s`;
}
function bytes(value: number) {
  if (value < 1024) return `${value} B`;
  const unit = Math.min(Math.floor(Math.log(value) / Math.log(1024)), 4);
  return `${(value / 1024 ** unit).toFixed(1)} ${["B", "KiB", "MiB", "GiB", "TiB"][unit]}`;
}

export function AdminWorldBackupStatus({ data }: { data: AdminWorldBackup }) {
  const current = phaseStep[data.phase];
  const transfer = data.phase === "downloading" || data.phase === "uploading";
  const done = data.transferred_bytes ?? 0;
  const total = data.total_bytes ?? 0;
  const percent = total > 0 ? Math.min(100, Math.round((done / total) * 100)) : undefined;
  const rows = [
    [
      "Minecraft",
      data.server_state || "Not checked yet",
      data.server_checked_at ? `Checked ${timeLabel(data.server_checked_at)}` : undefined,
    ],
    [
      "Panel backup",
      panelLabels[data.panel_status || ""] || "Not checked yet",
      data.panel_checked_at ? `Checked ${timeLabel(data.panel_checked_at)}` : undefined,
    ],
    [
      "Next background check",
      data.next_check_at
        ? timeLabel(data.next_check_at)
        : data.running
          ? "Current step is in progress"
          : "No check scheduled",
      undefined,
    ],
    [
      "Current step",
      data.phase_started_at ? duration(data.phase_started_at) : "—",
      data.phase_started_at ? `Since ${timeLabel(data.phase_started_at)}` : undefined,
    ],
    [
      "Restart window",
      data.offline_started_at
        ? duration(data.offline_started_at, data.server_online_at)
        : "Not started",
      data.server_online_at
        ? "Minecraft returned to running"
        : data.offline_started_at
          ? "Includes stopping and startup"
          : undefined,
    ],
    ["Latest published copy", timeLabel(data.last_success), undefined],
  ];
  return (
    <Box border="1px solid #ffffff20" borderRadius="8px" overflow="hidden" mb={5}>
      <Box p={{ base: 4, md: 5 }} role="status" aria-live="polite">
        <Flex gap={3} align="center" wrap="wrap" mb={2}>
          <Text color="#ffcc00" fontWeight="600">
            {data.configured
              ? backupPhases[data.phase]
              : "World backups are disabled or not configured."}
          </Text>
          {data.retrying && (
            <Text
              fontSize="12px"
              color="#ffba93"
              border="1px solid #ffba9340"
              px={2}
              borderRadius="4px"
            >
              Retry scheduled
            </Text>
          )}
        </Flex>
        {data.message && (
          <Text color="#cccccc" fontSize="14px" lineHeight="1.7">
            {data.message}
          </Text>
        )}
        {data.started_at && (
          <Text fontSize="12px" color="#999999" mt={2}>
            Attempt started {timeLabel(data.started_at)}
          </Text>
        )}
        {data.restart_at && data.phase === "announcing" && (
          <Text color="#ffcc00" mt={2} fontSize="14px">
            Restart planned for {timeLabel(data.restart_at)}
          </Text>
        )}
      </Box>
      {data.last_error && (
        <Box
          role="alert"
          mx={{ base: 4, md: 5 }}
          mb={4}
          p={3}
          bg="#ffba930b"
          borderLeft="2px solid #ffba93"
        >
          <Text fontSize="13px" fontWeight="600" color="#ffba93" mb={1}>
            {data.retrying
              ? "Last operation failed; recovery or a background retry is scheduled."
              : "Last error"}
          </Text>
          <Text fontSize="13px" color="#e0c0ac" overflowWrap="anywhere">
            {data.last_error}
          </Text>
        </Box>
      )}
      <Grid
        templateColumns={{ base: "repeat(2, minmax(0, 1fr))", lg: "repeat(6, minmax(0, 1fr))" }}
        gap={3}
        px={{ base: 4, md: 5 }}
        pb={5}
      >
        {steps.map((step, index) => (
          <Box
            key={step}
            borderTop={`2px solid ${current !== undefined && index <= current ? "#ffcc00" : "#ffffff20"}`}
            pt={2}
          >
            <Text
              fontSize="11px"
              color={current !== undefined && index < current ? "#ffcc00" : "#999999"}
            >
              {current !== undefined && index < current ? "Done" : `Step ${index + 1}`}
            </Text>
            <Text
              mt={1}
              fontSize="12px"
              color={index === current ? "#ffcc00" : "#cccccc"}
              fontWeight={index === current ? "600" : "400"}
            >
              {step}
            </Text>
          </Box>
        ))}
      </Grid>
      <Grid
        as="dl"
        templateColumns={{ base: "1fr", md: "repeat(3, minmax(0, 1fr))" }}
        gap={5}
        borderTop="1px solid #ffffff14"
        p={{ base: 4, md: 5 }}
        bg="#ffffff03"
      >
        {rows.map(([label, value, detail]) => (
          <Box key={label}>
            <Text
              as="dt"
              fontSize="11px"
              color="#999999"
              textTransform="uppercase"
              letterSpacing=".6px"
            >
              {label}
            </Text>
            <Text
              as="dd"
              fontSize="14px"
              color="#eeeeee"
              mt={1}
              textTransform={label === "Minecraft" ? "capitalize" : undefined}
            >
              {value}
            </Text>
            {detail && (
              <Text fontSize="11px" color="#999999" mt={1}>
                {detail}
              </Text>
            )}
          </Box>
        ))}
      </Grid>
      {transfer && (
        <Box px={{ base: 4, md: 5 }} pb={5} bg="#ffffff03">
          <Flex justify="space-between" gap={3} fontSize="12px" mb={2} color="#cccccc">
            <Text>{data.phase === "uploading" ? "ZIP uploaded" : "Panel archive downloaded"}</Text>
            <Text>
              {bytes(done)}
              {total > 0 ? ` / ${bytes(total)}` : ""}
            </Text>
          </Flex>
          {percent !== undefined && (
            <Box
              role="progressbar"
              aria-label={
                data.phase === "uploading" ? "ZIP bytes uploaded" : "Archive bytes downloaded"
              }
              aria-valuenow={percent}
              aria-valuemin={0}
              aria-valuemax={100}
              h="5px"
              bg="#ffffff15"
              borderRadius="full"
              overflow="hidden"
            >
              <Box w={`${percent}%`} h="full" bg="#ffcc00" />
            </Box>
          )}
          <Text mt={2} fontSize="11px" color="#999999">
            {percent === 100
              ? "All bytes transferred; finishing this step."
              : data.phase === "uploading"
                ? "Updated after each uploaded part."
                : "ZIP preparation happens as the archive downloads."}
          </Text>
        </Box>
      )}
      {data.phase === "waiting_backup" && data.panel_status !== "completed" && (
        <Text px={{ base: 4, md: 5 }} pb={4} color="#999999" fontSize="12px">
          The Panel does not provide an archive completion percentage. The worker checks once per
          minute without stopping Minecraft again.
        </Text>
      )}
      {!!data.events?.length && (
        <Box as="details" borderTop="1px solid #ffffff14" p={{ base: 4, md: 5 }}>
          <Box
            as="summary"
            cursor="pointer"
            color="#cccccc"
            fontSize="13px"
            _focusVisible={{ outline: "2px solid #ffcc00", outlineOffset: "4px" }}
          >
            Recent activity · {data.events.length} updates
          </Box>
          <Flex as="ol" direction="column" gap={3} mt={4} listStyleType="none">
            {[...data.events].reverse().map((event, index) => (
              <Box as="li" key={`${event.at}-${index}`} borderLeft="1px solid #ffffff24" pl={3}>
                <Text fontSize="11px" color="#999999">
                  {timeLabel(event.at)}
                </Text>
                <Text fontSize="13px" color="#cccccc" mt={1} overflowWrap="anywhere">
                  {event.message}
                </Text>
              </Box>
            ))}
          </Flex>
        </Box>
      )}
    </Box>
  );
}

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
    busy ||
    !data?.configured ||
    data.running ||
    data.retrying ||
    data.phase === "recovering" ||
    !!error;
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
      <Text color="#bbbbbb" lineHeight="1.8" mb={3}>
        Start a backup with a 15-minute countdown or restart now. Minecraft stops cleanly, the Panel
        accepts the world backup, and Minecraft starts again right away. The worker checks the
        background backup every minute, then prepares and publishes the ZIP. Five minutes is the
        restart target; slow startup or Panel failures can take longer.
      </Text>
      <Box mb={5} p={3} bg="#ffcc0008" borderLeft="2px solid #ffcc0060">
        <Text fontSize="13px" color="#c9c0a1" lineHeight="1.7">
          The Panel archives live world files after restart. Saves made during archiving can enter
          the backup. A filesystem snapshot is needed for a single point-in-time copy. Member
          requests only notify you; backups start here.
        </Text>
      </Box>
      {data ? (
        <AdminWorldBackupStatus data={data} />
      ) : (
        <Text color="#ffcc00" mb={4} role="status">
          Loading backup status…
        </Text>
      )}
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
        This page refreshes every 5 seconds. Panel backup checks run every minute. Accepted backups
        continue if you leave this page or the worker restarts.
      </Text>
    </Box>
  );
}
