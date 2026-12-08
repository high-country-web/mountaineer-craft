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

let running = false;
let reportedConfigError = false;
const job: Job = {
  name: "worldBackup",
  interval: 60000,
  runOnStart: true,
  async run() {
    if (running) return;
    running = true;
    try {
      let config;
      try {
        config = backupConfig();
      } catch {
        if (!reportedConfigError)
          logger.error(
            "Nightly world backup configuration is invalid; job disabled. Check WORLD_BACKUP_* and R2 settings.",
          );
        reportedConfigError = true;
        return;
      }
      if (!config) return;
      const state = await loadState(config);
      const panel = panelClient(config);
      await recoverServer(config, state, panel);
      if (!(await cleanupBackup(config, state, panel))) return;
      const date = scheduledDate(new Date(), config.time, config.timezone);
      if (!date || state.date === date) return;
      state.date = date;
      state.status = "started";
      await saveState(config, state);
      logger.info("Nightly world backup started.");
      await runBackup(config, state, panel);
      logger.info("Nightly world ZIP published; latest download replaced successfully.");
    } catch {
      // SDK and fetch errors may contain signed URLs or credentials. Never log them.
      logger.error(
        "Nightly world backup/recovery failed. Previous ZIP retained unless publishing already completed. Check Panel access, backup slots, R2, and bot disk space; recovery retries next minute.",
      );
    } finally {
      running = false;
    }
  },
};
export default job;
