package worker

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type BackupProgress struct {
	BackupDetails
	Configured  bool       `json:"configured"`
	Running     bool       `json:"running"`
	Phase       string     `json:"phase"`
	StartedAt   *time.Time `json:"started_at"`
	LastSuccess *time.Time `json:"last_success"`
	LastError   string     `json:"last_error,omitempty"`
}

type BackupEvent struct {
	At      time.Time `json:"at"`
	Message string    `json:"message"`
}

// Details describe observed work, not a fabricated Panel completion percentage.
type BackupDetails struct {
	Message          string        `json:"message,omitempty"`
	UpdatedAt        *time.Time    `json:"updated_at,omitempty"`
	PhaseStartedAt   *time.Time    `json:"phase_started_at,omitempty"`
	RestartAt        *time.Time    `json:"restart_at,omitempty"`
	OfflineStartedAt *time.Time    `json:"offline_started_at,omitempty"`
	ServerOnlineAt   *time.Time    `json:"server_online_at,omitempty"`
	ServerState      string        `json:"server_state,omitempty"`
	ServerCheckedAt  *time.Time    `json:"server_checked_at,omitempty"`
	PanelStatus      string        `json:"panel_status,omitempty"`
	PanelBackupID    string        `json:"panel_backup_id,omitempty"`
	PanelCheckedAt   *time.Time    `json:"panel_checked_at,omitempty"`
	NextCheckAt      *time.Time    `json:"next_check_at,omitempty"`
	TransferredBytes int64         `json:"transferred_bytes"`
	TotalBytes       int64         `json:"total_bytes"`
	PanelBytes       int64         `json:"panel_bytes"`
	Retrying         bool          `json:"retrying"`
	Events           []BackupEvent `json:"events,omitempty"`
}

type Backup struct {
	mu            sync.Mutex
	c             Config
	state         backupState
	progress      BackupProgress
	busy, blocked bool
	queue         chan bool
	panel         panelAPI
	store         archiveStore
	wait          func(context.Context, time.Duration) error
	now           func() time.Time
}

func NewBackup(c Config) (*Backup, error) {
	b := &Backup{c: c, queue: make(chan bool, 1), panel: newPanel(c), wait: wait, now: time.Now, progress: BackupProgress{Configured: c.Enabled, Phase: "idle"}}
	if !c.Enabled {
		return b, nil
	}
	if err := os.MkdirAll(c.Directory, 0700); err != nil {
		return nil, err
	}
	s, err := loadBackupState(c)
	if err != nil {
		return nil, err
	}
	b.state = s
	b.progress.StartedAt, b.progress.LastSuccess, b.progress.LastError = s.StartedAt, s.LastSuccess, s.LastError
	b.progress.BackupDetails = s.Details
	switch {
	case b.pendingPublication():
		b.progress.Phase = "recovering"
		b.progress.Message = "Resuming the accepted Panel backup; no new restart countdown will be started."
	case s.Status == "published":
		b.progress.Phase = "complete"
	case s.LastError != "" || s.Status == "failed":
		b.progress.Phase = "failed"
	case s.Status != "":
		b.progress.Phase = "interrupted"
		log.Print("[WARN] Backup worker restored an unfinished attempt; recovery runs without starting a new capture")
	}
	// Hold the start gate until startup recovery and cleanup have completed.
	b.busy = true
	b.store = newR2(c)
	return b, nil
}

func (b *Backup) Snapshot() BackupProgress {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.progress
	p.Running = b.busy || b.blocked
	p.Events = append([]BackupEvent(nil), p.Events...)
	return p
}

func (b *Backup) Start(immediate bool) (BackupProgress, int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.c.Enabled {
		return b.progress, 503, errors.New("backup_not_configured")
	}
	if b.busy || b.blocked {
		return b.progress, 409, errors.New("backup_running")
	}
	now := b.now().UTC()
	b.state.StartedAt = &now
	b.state.Status = "started"
	b.state.Phase = "checking"
	b.state.LastError = ""
	b.state.Details = BackupDetails{Message: "Checking the server, world folders and storage before announcing a restart.", UpdatedAt: &now, PhaseStartedAt: &now, ServerState: "unknown", PanelStatus: "not_started", Events: []BackupEvent{{At: now, Message: "Manual backup accepted."}}}
	// The accepted work is durable before responding; a restart marks it interrupted
	// instead of silently restarting a potentially announced shutdown countdown.
	if err := saveBackupState(b.c, b.state); err != nil {
		return b.progress, 503, err
	}
	b.progress = BackupProgress{BackupDetails: b.state.Details, Configured: true, Running: true, Phase: "checking", StartedAt: &now, LastSuccess: b.state.LastSuccess}
	b.busy = true
	b.queue <- immediate
	log.Printf("[INFO] Manual world backup accepted (immediate=%t)", immediate)
	return b.progress, 202, nil
}

func (b *Backup) pendingPublication() bool {
	return b.state.Status == "panel_pending" || b.state.Status == "panel_ready" || b.state.Status == "publishing"
}

func (b *Backup) hasWork() bool {
	return b.state.RestartNeeded || b.state.BackupID != "" || b.state.BackupName != "" || b.pendingPublication()
}

func (b *Backup) Run(ctx context.Context) {
	if b.c.Enabled {
		b.maintain(ctx)
	}
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	reset := func() {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(time.Minute)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case immediate := <-b.queue:
			err := b.runBackup(ctx, immediate)
			if err != nil {
				b.recordFailure(err)
			}
			if err == nil && ctx.Err() == nil {
				b.maintain(ctx)
			} else {
				b.mu.Lock()
				b.busy = false
				b.blocked = b.hasWork()
				b.mu.Unlock()
			}
			reset()
		case <-timer.C:
			b.mu.Lock()
			needed := b.c.Enabled && !b.busy && b.blocked
			if needed {
				b.busy = true
			}
			b.mu.Unlock()
			if needed {
				b.maintain(ctx)
			}
			reset()
		}
	}
}

func (b *Backup) updateDetails(change func(*BackupDetails)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	change(&b.state.Details)
	now := b.now().UTC()
	b.state.Details.UpdatedAt = &now
	b.progress.BackupDetails = b.state.Details
}

var phaseMessages = map[string]string{
	"checking":        "Checking the server, world folders and R2 storage.",
	"announcing":      "Sending restart warnings to Minecraft and Discord.",
	"stopping":        "Requesting a clean shutdown and waiting for Minecraft to stop.",
	"starting_backup": "Minecraft is stopped. Asking the Panel to start the world backup.",
	"restarting":      "Starting Minecraft now; the Panel backup can continue in the background.",
	"waiting_backup":  "Waiting for the Panel backup to finish. Its status is checked once per minute.",
	"downloading":     "Downloading the completed Panel archive and preparing the world ZIP.",
	"uploading":       "Uploading the ZIP to R2. The existing download remains available until upload finishes.",
	"cleaning":        "Removing this attempt's temporary Panel backup and local ZIP.",
	"complete":        "The fresh world download is published and temporary files have been cleaned up.",
	"failed":          "This attempt could not be published. Review the error and recovery status below.",
	"interrupted":     "An earlier attempt was interrupted; recovery and cleanup are complete.",
}

func (b *Backup) phase(phase string) error {
	now := b.now().UTC()
	changed := b.state.Phase != phase
	b.state.Phase = phase
	b.updateDetails(func(d *BackupDetails) {
		if changed || d.PhaseStartedAt == nil {
			d.PhaseStartedAt = &now
		}
		d.Message = phaseMessages[phase]
		if changed {
			d.Events = append(d.Events, BackupEvent{At: now, Message: d.Message})
			if len(d.Events) > 24 {
				d.Events = append([]BackupEvent(nil), d.Events[len(d.Events)-24:]...)
			}
		}
	})
	b.mu.Lock()
	b.progress.Phase = phase
	b.mu.Unlock()
	if err := saveBackupState(b.c, b.state); err != nil {
		return fmt.Errorf("persist phase %s: %w", phase, err)
	}
	if changed {
		log.Printf("[INFO] World backup phase: %s", phase)
	}
	return nil
}

func (b *Backup) observePower(ctx context.Context) (string, error) {
	current, err := powerState(ctx, b.panel)
	if err == nil {
		now := b.now().UTC()
		b.updateDetails(func(d *BackupDetails) { d.ServerState = current; d.ServerCheckedAt = &now })
	}
	return current, err
}

var urlInError = regexp.MustCompile(`https?://[^\s<>"']+`)

func (b *Backup) errorDetails(err error) string {
	detail := err.Error()
	for _, secret := range []string{b.c.PanelToken, b.c.AccessKey, b.c.Secret, b.c.ControlToken} {
		if secret != "" {
			detail = strings.ReplaceAll(detail, secret, "[redacted]")
		}
	}
	detail = urlInError.ReplaceAllString(detail, "[URL redacted]")
	detail = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(detail)
	if len(detail) > 1200 {
		detail = detail[:1200]
	}
	return detail
}

func (b *Backup) recordFailure(err error) {
	detail := b.errorDetails(fmt.Errorf("during %s: %w", b.state.Phase, err))
	// An accepted archive or completed upload must survive recoverable failures.
	retry := b.pendingPublication() || b.state.Status == "published"
	if !retry {
		b.state.Status, b.state.Phase = "failed", "failed"
	}
	b.state.LastError = detail
	now, next := b.now().UTC(), b.now().UTC().Add(time.Minute)
	b.updateDetails(func(d *BackupDetails) {
		d.Retrying = retry || b.state.RestartNeeded || b.state.BackupID != "" || b.state.BackupName != ""
		if d.Retrying {
			d.NextCheckAt = &next
		}
		if !retry {
			d.Message = phaseMessages["failed"]
			if d.Retrying {
				d.Message = "This attempt will not be published. Server recovery and temporary-file cleanup will finish before another attempt can start."
			}
			d.PhaseStartedAt = &now
		}
		eventDetail := []rune(detail)
		if len(eventDetail) > 240 {
			eventDetail = eventDetail[:240]
		}
		d.Events = append(d.Events, BackupEvent{At: now, Message: string(eventDetail)})
		if len(d.Events) > 24 {
			d.Events = append([]BackupEvent(nil), d.Events[len(d.Events)-24:]...)
		}
	})
	if saveErr := saveBackupState(b.c, b.state); saveErr != nil {
		log.Printf("[ERROR] Persist backup failure: %s", b.errorDetails(saveErr))
	}
	b.mu.Lock()
	b.progress.Phase = b.state.Phase
	b.progress.LastError = detail
	b.mu.Unlock()
	log.Printf("[ERROR] World backup/recovery failed %s", detail)
}

func (b *Backup) clearRetry() {
	b.state.LastError = ""
	b.mu.Lock()
	b.progress.LastError = ""
	b.mu.Unlock()
	b.updateDetails(func(d *BackupDetails) { d.Retrying = false })
}

func (b *Backup) maintain(ctx context.Context) {
	b.updateDetails(func(d *BackupDetails) { d.NextCheckAt = nil })
	err := b.advance(ctx)
	if err != nil {
		b.recordFailure(err)
	}
	b.mu.Lock()
	b.blocked = err != nil || b.hasWork()
	if b.blocked {
		next := b.now().UTC().Add(time.Minute)
		b.state.Details.NextCheckAt = &next
		b.progress.NextCheckAt = &next
	}
	b.mu.Unlock()
	// Persist the next check and final observed state for a worker restart.
	if saveErr := saveBackupState(b.c, b.state); saveErr != nil {
		b.recordFailure(fmt.Errorf("persist backup progress: %w", saveErr))
		b.mu.Lock()
		b.blocked = true
		b.mu.Unlock()
	}
	b.mu.Lock()
	b.busy = false
	b.mu.Unlock()
}

func (b *Backup) advance(ctx context.Context) error {
	if b.state.RestartNeeded {
		if err := b.phase("restarting"); err != nil {
			return err
		}
		if err := b.recoverServer(ctx); err != nil {
			return err
		}
	}
	if b.pendingPublication() {
		if err := b.reconcileBackup(ctx); err != nil {
			return err
		}
		if b.state.BackupID == "" {
			b.state.Status = "failed"
			return errors.New("the accepted Panel backup could not be found; a new capture was not started")
		}
		if b.state.Status == "panel_pending" {
			now := b.now().UTC()
			details, err := backupDetails(ctx, b.panel, b.state.BackupID)
			b.updateDetails(func(d *BackupDetails) { d.PanelCheckedAt = &now; d.PanelBackupID = b.state.BackupID })
			if err != nil {
				var missing *panelError
				if errors.As(err, &missing) && missing.status == 404 {
					b.state.Status = "failed"
					b.updateDetails(func(d *BackupDetails) { d.PanelStatus = "missing" })
				}
				return err
			}
			if details.CompletedAt == nil {
				b.clearRetry()
				b.updateDetails(func(d *BackupDetails) { d.PanelStatus = "in_progress" })
				if _, err := b.observePower(ctx); err != nil {
					return err
				}
				return b.phase("waiting_backup")
			}
			if !details.Successful {
				b.state.Status = "failed"
				b.updateDetails(func(d *BackupDetails) { d.PanelStatus = "failed" })
				return errors.New("Pterodactyl reported that the backup failed; the published download was not replaced")
			}
			b.state.Status = "panel_ready"
			b.clearRetry()
			b.updateDetails(func(d *BackupDetails) {
				d.PanelStatus = "completed"
				d.TotalBytes = max(int64(0), details.Bytes)
				d.PanelBytes = d.TotalBytes
			})
			if err := saveBackupState(b.c, b.state); err != nil {
				return err
			}
		}
		current, err := b.observePower(ctx)
		if err != nil {
			return err
		}
		if current != "running" {
			if err := b.phase("waiting_backup"); err != nil {
				return err
			}
			b.updateDetails(func(d *BackupDetails) {
				d.Message = "The Panel backup is complete. Waiting for Minecraft to be running before preparing the download."
			})
			return nil
		}
		if err := b.publishBackup(ctx); err != nil {
			return err
		}
	}
	if b.state.BackupID != "" || b.state.BackupName != "" {
		if err := b.phase("cleaning"); err != nil {
			return err
		}
	}
	ready, err := b.cleanup(ctx)
	if err != nil {
		return err
	}
	if !ready {
		return b.phase("cleaning")
	}
	if err := removeIfPresent(filepath.Join(b.c.Directory, "world.zip")); err != nil {
		return err
	}
	b.updateDetails(func(d *BackupDetails) { d.NextCheckAt = nil; d.Retrying = false })
	if b.state.Status == "published" {
		b.clearRetry()
		return b.phase("complete")
	}
	if b.state.LastError != "" {
		return b.phase("failed")
	}
	if b.state.Status != "" {
		return b.phase("interrupted")
	}
	return nil
}

func removeIfPresent(file string) error {
	err := os.Remove(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (b *Backup) waitPower(ctx context.Context, target string) error {
	for {
		current, err := b.observePower(ctx)
		if err != nil {
			return fmt.Errorf("wait for server %s: %w", target, err)
		}
		if current == target {
			return nil
		}
		if err = b.wait(ctx, 20*time.Second); err != nil {
			return fmt.Errorf("wait for server %s (last state %s): %w", target, current, err)
		}
	}
}

// Keep Panel status visible during a slow startup without delaying the start
// request or turning a Panel-status failure into a recovery failure.
func (b *Backup) observePendingArchive(ctx context.Context) {
	if !b.pendingPublication() || b.state.BackupID == "" {
		return
	}
	now := b.now().UTC()
	if checked := b.state.Details.PanelCheckedAt; checked != nil && now.Sub(*checked) < time.Minute {
		return
	}
	details, err := backupDetails(ctx, b.panel, b.state.BackupID)
	next := b.now().UTC().Add(time.Minute)
	b.updateDetails(func(d *BackupDetails) {
		d.PanelCheckedAt = &now
		d.NextCheckAt = &next
		if err != nil {
			d.PanelStatus = "unknown"
			return
		}
		d.PanelStatus = "in_progress"
		if details.CompletedAt != nil {
			if details.Successful {
				d.PanelStatus = "completed"
				d.PanelBytes = max(int64(0), details.Bytes)
			} else {
				d.PanelStatus = "failed"
			}
		}
	})
	if err != nil {
		log.Printf("[WARN] Backup status check during startup: %s", b.errorDetails(err))
	}
}

func (b *Backup) recoverServer(parent context.Context) error {
	if !b.state.RestartNeeded {
		return nil
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	defer cancel()
	current, err := b.observePower(ctx)
	if err != nil {
		return fmt.Errorf("restart server: read power state: %w", err)
	}
	if current == "running" {
		if err = b.wait(ctx, 25*time.Second); err != nil {
			return fmt.Errorf("restart server: confirm running: %w", err)
		}
		current, err = b.observePower(ctx)
		if err != nil {
			return fmt.Errorf("restart server: confirm power state: %w", err)
		}
	}
	for current != "running" {
		// A stop may still be in progress when capture times out. Wait for it
		// to finish, and recheck after each start in case startup falls offline.
		if current == "offline" {
			log.Print("[INFO] Backup recovery requesting server start")
			if err = b.panel.request(ctx, "/power", "POST", map[string]string{"signal": "start"}, nil); err != nil {
				return fmt.Errorf("restart server: request start: %w", err)
			}
		}
		b.observePendingArchive(ctx)
		if err = b.wait(ctx, 20*time.Second); err != nil {
			return fmt.Errorf("restart server: wait for running (last state %s): %w", current, err)
		}
		current, err = b.observePower(ctx)
		if err != nil {
			return fmt.Errorf("restart server: read power state: %w", err)
		}
	}
	b.state.RestartNeeded = false
	now := b.now().UTC()
	b.updateDetails(func(d *BackupDetails) { d.ServerOnlineAt = &now })
	return saveBackupState(b.c, b.state)
}

func (b *Backup) reconcileBackup(ctx context.Context) error {
	if b.state.BackupID == "" && b.state.BackupName != "" {
		for page := 1; ; page++ {
			if page > 100 {
				return errors.New("backup list is too large")
			}
			var result struct {
				Data []struct {
					Attributes panelBackup `json:"attributes"`
				} `json:"data"`
				Meta struct {
					Pagination struct {
						TotalPages int `json:"total_pages"`
					} `json:"pagination"`
				} `json:"meta"`
			}
			if err := b.panel.request(ctx, fmt.Sprintf("/backups?page=%d", page), "GET", nil, &result); err != nil {
				return err
			}
			if result.Data == nil || result.Meta.Pagination.TotalPages < 1 {
				return errors.New("invalid backup reconciliation response")
			}
			for _, item := range result.Data {
				if item.Attributes.Name == b.state.BackupName {
					b.state.BackupID = item.Attributes.UUID
					if !uuidPattern.MatchString(b.state.BackupID) {
						return errors.New("invalid reconciled backup ID")
					}
					break
				}
			}
			if b.state.BackupID != "" || page >= result.Meta.Pagination.TotalPages {
				break
			}
		}
		if b.state.BackupID == "" {
			b.state.BackupName = ""
		}
		if err := saveBackupState(b.c, b.state); err != nil {
			return err
		}
	}
	return nil
}

func (b *Backup) cleanup(ctx context.Context) (bool, error) {
	if err := b.reconcileBackup(ctx); err != nil {
		return false, err
	}
	if b.state.BackupID == "" {
		return true, nil
	}
	details, err := backupDetails(ctx, b.panel, b.state.BackupID)
	if err == nil {
		if details.CompletedAt == nil {
			return false, nil
		}
		err = b.panel.request(ctx, "/backups/"+b.state.BackupID, "DELETE", nil, nil)
	}
	var pe *panelError
	if err != nil && !(errors.As(err, &pe) && pe.status == 404) {
		return false, err
	}
	b.state.BackupID, b.state.BackupName = "", ""
	return true, saveBackupState(b.c, b.state)
}

func (b *Backup) worldIgnores(ctx context.Context) (string, error) {
	var result struct {
		Data []struct {
			Attributes struct {
				Name    string `json:"name"`
				File    bool   `json:"is_file"`
				Symlink bool   `json:"is_symlink"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := b.panel.request(ctx, "/files/list?directory=%2F", "GET", nil, &result); err != nil {
		return "", err
	}
	allowed := map[string]bool{}
	for _, folder := range b.c.Folders {
		allowed[folder] = true
		found := false
		for _, item := range result.Data {
			f := item.Attributes
			if f.Name == folder && !f.File && !f.Symlink {
				found = true
			}
		}
		if !found {
			return "", fmt.Errorf("world folder not found: %s", folder)
		}
	}
	ignored := []string{}
	for _, item := range result.Data {
		name := item.Attributes.Name
		if allowed[name] {
			continue
		}
		if name == "" || strings.ContainsAny(name, "\r\n/") {
			return "", errors.New("unsupported root filename")
		}
		var escaped strings.Builder
		escaped.WriteByte('/')
		for _, r := range name {
			if strings.ContainsRune(`\*?[]!# `, r) {
				escaped.WriteByte('\\')
			}
			escaped.WriteRune(r)
		}
		ignored = append(ignored, escaped.String())
	}
	if len(ignored) == 0 {
		return "/__world_download_unused_ignore__", nil
	}
	return strings.Join(ignored, "\n"), nil
}

func (b *Backup) preflight(ctx context.Context) (string, error) {
	check, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	if err := b.store.check(check); err != nil {
		return "", err
	}
	ignored, err := b.worldIgnores(ctx)
	if err != nil {
		return "", err
	}
	var server struct {
		Attributes struct {
			Limits struct {
				Backups *int `json:"backups"`
			} `json:"feature_limits"`
		} `json:"attributes"`
	}
	var backups struct {
		Meta struct {
			Count *int `json:"backup_count"`
		} `json:"meta"`
	}
	if err = b.panel.request(ctx, "", "GET", nil, &server); err != nil {
		return "", err
	}
	if err = b.panel.request(ctx, "/backups", "GET", nil, &backups); err != nil {
		return "", err
	}
	limit, count := server.Attributes.Limits.Backups, backups.Meta.Count
	if limit == nil || count == nil || *count < 0 || *limit <= *count {
		return "", errors.New("a free Pterodactyl backup slot is required")
	}
	current, err := b.observePower(ctx)
	if err != nil {
		return "", err
	}
	if current != "running" {
		return "", errors.New("server is not running; backup skipped")
	}
	return ignored, nil
}

func (b *Backup) announce(ctx context.Context, immediate bool) error {
	shutdown := b.now().Add(15 * time.Minute)
	if !immediate {
		b.updateDetails(func(d *BackupDetails) { d.RestartAt = &shutdown })
	}
	for i, warning := range []struct {
		remaining          time.Duration
		minecraft, discord string
	}{
		// Paper rejects legacy section-sign color codes in console input.
		{15 * time.Minute, "⚠ Restart in 15 minutes!", "The server will restart in 15 minutes!"},
		{5 * time.Minute, "⚠ Restart in 5 minutes!", "The server will restart in 5 minutes!"},
		{0, "⚠ Server Restarting!", "The server is now restarting!"},
	} {
		if immediate && warning.remaining > 0 {
			continue
		}
		if i > 0 && !immediate {
			if err := b.wait(ctx, max(time.Duration(0), shutdown.Add(-warning.remaining).Sub(b.now()))); err != nil {
				return err
			}
		}
		current, err := b.observePower(ctx)
		if err != nil {
			return err
		}
		if current != "running" {
			return errors.New("server stopped during restart announcement; backup skipped")
		}
		for _, command := range []string{"say " + warning.minecraft, "discordsrv broadcast :warning: **" + warning.discord + "** :warning:"} {
			if err = b.panel.request(ctx, "/command", "POST", map[string]string{"command": command}, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

// Only the clean stop and Panel acceptance are inside the restart window.
// A Panel acceptance is not a filesystem snapshot: archiving can overlap live saves.
func (b *Backup) capture(parent context.Context, ignored string) (err error) {
	budget := min(b.c.OfflineTimeout, 5*time.Minute)
	deadline := time.Now().Add(budget)
	ctx, cancel := context.WithTimeout(parent, budget*3/5)
	defer cancel()
	step := "persist stop intent"
	id := make([]byte, 16)
	if _, err = rand.Read(id); err != nil {
		return err
	}
	id[6], id[8] = (id[6]&0x0f)|0x40, (id[8]&0x3f)|0x80
	b.state.RestartNeeded = true
	b.state.BackupName = fmt.Sprintf("world-download-%x-%x-%x-%x-%x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16])
	b.state.Status = "starting_backup"
	now := b.now().UTC()
	b.updateDetails(func(d *BackupDetails) { d.OfflineStartedAt = &now; d.ServerOnlineAt = nil; d.RestartAt = nil })
	if err = saveBackupState(b.c, b.state); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = fmt.Errorf("backup kickoff: %s: %w", step, err)
		}
		phaseErr := b.phase("restarting")
		recovery, stop := context.WithDeadline(context.Background(), deadline)
		defer stop()
		recoveryErr := b.recoverServer(recovery)
		if recoveryErr != nil && recovery.Err() != nil {
			recoveryErr = fmt.Errorf("Minecraft did not reach running within the %s restart target; recovery and the accepted backup will be checked again: %w", budget, recoveryErr)
		}
		err = errors.Join(err, phaseErr, recoveryErr)
	}()
	if err = b.phase("stopping"); err != nil {
		return err
	}
	step = "request server stop"
	if err = b.panel.request(ctx, "/power", "POST", map[string]string{"signal": "stop"}, nil); err != nil {
		return err
	}
	step = "wait for server offline"
	if err = b.waitPower(ctx, "offline"); err != nil {
		return err
	}
	if err = b.phase("starting_backup"); err != nil {
		return err
	}
	// Persist before the POST: after an ambiguous response, reconcile by our unique name.
	b.state.Status = "panel_pending"
	b.updateDetails(func(d *BackupDetails) { d.PanelStatus = "requested" })
	if err = saveBackupState(b.c, b.state); err != nil {
		return err
	}
	var created struct {
		Attributes panelBackup `json:"attributes"`
	}
	step = "request Panel backup"
	if err = b.panel.request(ctx, "/backups", "POST", map[string]string{"name": b.state.BackupName, "ignored": ignored}, &created); err != nil {
		return err
	}
	if !uuidPattern.MatchString(created.Attributes.UUID) {
		return errors.New("invalid backup identifier")
	}
	b.state.BackupID = created.Attributes.UUID
	b.updateDetails(func(d *BackupDetails) { d.PanelBackupID = b.state.BackupID; d.PanelStatus = "in_progress" })
	if err = saveBackupState(b.c, b.state); err != nil {
		return err
	}
	log.Print("[INFO] Panel accepted world backup; restarting Minecraft without waiting for archive completion")
	return nil
}

func (b *Backup) runBackup(ctx context.Context, immediate bool) error {
	ignored, err := b.preflight(ctx)
	if err != nil {
		return err
	}
	if err = b.phase("announcing"); err != nil {
		return err
	}
	if err = b.announce(ctx, immediate); err != nil {
		return err
	}
	return b.capture(ctx, ignored)
}

type backupTransferReader struct {
	source   io.Reader
	total    int64
	last     time.Time
	progress func(int64)
}

func (r *backupTransferReader) Read(p []byte) (int, error) {
	n, err := r.source.Read(p)
	r.total += int64(n)
	if time.Since(r.last) >= time.Second || err != nil {
		r.progress(r.total)
		r.last = time.Now()
	}
	return n, err
}

func (b *Backup) publishBackup(ctx context.Context) (err error) {
	b.state.Status = "publishing"
	b.clearRetry()
	b.updateDetails(func(d *BackupDetails) { d.TransferredBytes = 0; d.TotalBytes = d.PanelBytes })
	if err = b.phase("downloading"); err != nil {
		return err
	}
	publish, cancel := context.WithTimeout(ctx, 6*time.Hour)
	defer cancel()
	zipPath := filepath.Join(b.c.Directory, "world.zip")
	if err = removeIfPresent(zipPath); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, removeIfPresent(zipPath)) }()
	source, err := b.panel.download(publish, b.state.BackupID)
	if err != nil {
		var missing *panelError
		if errors.As(err, &missing) && missing.status == 404 {
			b.state.Status = "failed"
		}
		return err
	}
	stopClose := context.AfterFunc(publish, func() { source.Close() })
	defer stopClose()
	reader := &backupTransferReader{source: source, progress: func(n int64) { b.updateDetails(func(d *BackupDetails) { d.TransferredBytes = n }) }}
	err = worldZIP(publish, reader, zipPath, b.c.Folders, b.c.MaxBytes)
	closeErr := source.Close()
	if err != nil {
		var network net.Error
		if publish.Err() == nil && !errors.As(err, &network) {
			b.state.Status = "failed"
		}
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	info, statErr := os.Stat(zipPath)
	if statErr != nil {
		return statErr
	}
	b.updateDetails(func(d *BackupDetails) { d.TransferredBytes = 0; d.TotalBytes = info.Size() })
	if err = b.phase("uploading"); err != nil {
		return err
	}
	if err = b.store.upload(publish, zipPath, func(done, total int64) {
		b.updateDetails(func(d *BackupDetails) { d.TransferredBytes = done; d.TotalBytes = total })
	}); err != nil {
		return err
	}
	now := b.now().UTC()
	b.state.LastSuccess, b.state.Status, b.state.LastError = &now, "published", ""
	b.mu.Lock()
	b.progress.LastSuccess = &now
	b.progress.LastError = ""
	b.mu.Unlock()
	if err = saveBackupState(b.c, b.state); err != nil {
		return err
	}
	log.Print("[INFO] World ZIP published; latest download replaced successfully")
	return nil
}
