import type { Job } from "../types/job.js";
import logger from "../utils/logger.js";
import {
  backupConfig,
  cleanupBackup,
  loadState,
  panelClient,
  recoverServer,
  runBackup,
  saveState,
  scheduledDate,
} from "../utils/worldBackup.js";
import { ensureBackupControl, type BackupProgress } from "../utils/worldBackupControl.js";

let running = false;
let reportedConfigError = false;
const progress: BackupProgress = {
  configured: false,
  running: false,
  phase: "idle",
  started_at: null,
  last_success: null,
};
const snapshot = () => ({ ...progress, running });

async function run(manual = false) {
  if (running) return;
  running = true;
  let previousPhase = progress.phase;
  let attempted = false;
  try {
    let config;
    try {
      config = backupConfig();
      progress.configured = !!config;
    } catch {
      progress.configured = false;
      if (!reportedConfigError)
        logger.error(
          "World backup configuration is invalid; job disabled. Check WORLD_BACKUP_* and R2 settings.",
        );
      reportedConfigError = true;
      return;
    }
    if (!config) return;
    progress.phase = "recovering";
    const state = await loadState(config);
    progress.last_success = state.lastSuccess ?? null;
    if (previousPhase === "idle" && state.status) {
      previousPhase = state.status === "published" ? "complete" : "failed";
    }
    const panel = panelClient(config);
    await recoverServer(config, state, panel);
    if (!(await cleanupBackup(config, state, panel))) return;
    const date = scheduledDate(new Date(), config.time, config.timezone);
    if (!manual && (!date || state.date === date)) {
      progress.phase = previousPhase === "recovering" ? "idle" : previousPhase;
      return;
    }
    // Manual runs leave the nightly date marker intact.
    if (!manual) state.date = date!;
    state.status = "started";
    await saveState(config, state);
    attempted = true;
    progress.started_at = new Date().toISOString();
    progress.phase = "checking";
    logger.info(`${manual ? "Manual" : "Nightly"} world backup started.`);
    await runBackup(config, state, panel, (phase) => {
      progress.phase = phase;
    });
    progress.last_success = state.lastSuccess ?? null;
    progress.phase = "complete";
    logger.info("World ZIP published; latest download replaced successfully.");
  } catch {
    progress.phase = "failed";
    logger.error(
      "World backup/recovery failed. Check Panel access, backup slots, R2, and bot disk space; recovery retries next minute.",
    );
  } finally {
    running = false;
    if (attempted && progress.phase !== "complete") progress.phase = "failed";
  }
}

const job: Job = {
  name: "worldBackup",
  interval: 60000,
  runOnStart: true,
  async run() {
    ensureBackupControl(
      snapshot,
      () => {
        if (running || progress.phase === "recovering") return false;
        void run(true);
        return true;
      },
      () => logger.error("World backup control listener unavailable; check port 4010."),
    );
    await run();
  },
};
export default job;
