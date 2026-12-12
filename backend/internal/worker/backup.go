package worker

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type BackupProgress struct {
	Configured  bool       `json:"configured"`
	Running     bool       `json:"running"`
	Phase       string     `json:"phase"`
	StartedAt   *time.Time `json:"started_at"`
	LastSuccess *time.Time `json:"last_success"`
	LastError   string     `json:"last_error,omitempty"`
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
	switch {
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
	p.Running = b.busy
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
	// The accepted work is durable before responding; a restart marks it interrupted
	// instead of silently restarting a potentially announced shutdown countdown.
	if err := saveBackupState(b.c, b.state); err != nil {
		return b.progress, 503, err
	}
	b.progress = BackupProgress{Configured: true, Running: true, Phase: "checking", StartedAt: &now, LastSuccess: b.state.LastSuccess}
	b.busy = true
	b.queue <- immediate
	log.Printf("[INFO] Manual world backup accepted (immediate=%t)", immediate)
	return b.progress, 202, nil
}

func (b *Backup) Run(ctx context.Context) {
	if b.c.Enabled {
		b.maintain(ctx)
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case immediate := <-b.queue:
			err := b.runBackup(ctx, immediate)
			if err != nil {
				b.recordFailure(err)
			}
			b.mu.Lock()
			b.busy = false
			b.blocked = b.state.RestartNeeded || b.state.BackupID != "" || b.state.BackupName != ""
			b.mu.Unlock()
		case <-ticker.C:
			b.mu.Lock()
			needed := b.c.Enabled && !b.busy && b.blocked
			if needed {
				b.busy = true
			}
			b.mu.Unlock()
			if needed {
				b.maintain(ctx)
			}
		}
	}
}

func (b *Backup) phase(phase string) error {
	b.state.Phase = phase
	if err := saveBackupState(b.c, b.state); err != nil {
		return fmt.Errorf("persist phase %s: %w", phase, err)
	}
	b.mu.Lock()
	b.progress.Phase = phase
	b.mu.Unlock()
	log.Printf("[INFO] World backup phase: %s", phase)
	return nil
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
	b.state.Status, b.state.Phase, b.state.LastError = "failed", "failed", detail
	if saveErr := saveBackupState(b.c, b.state); saveErr != nil {
		log.Printf("[ERROR] Persist backup failure: %s", b.errorDetails(saveErr))
	}
	b.mu.Lock()
	b.progress.Phase = "failed"
	b.progress.LastError = detail
	b.mu.Unlock()
	log.Printf("[ERROR] World backup/recovery failed %s", detail)
}

func (b *Backup) maintain(ctx context.Context) {
	err := b.recoverServer(ctx)
	ready := false
	if err == nil {
		ready, err = b.cleanup(ctx)
	}
	if err == nil {
		err = removeIfPresent(filepath.Join(b.c.Directory, "world.zip"))
	}
	if err != nil {
		b.recordFailure(err)
	}
	b.mu.Lock()
	b.busy = false
	b.blocked = err != nil || !ready
	if err == nil && !ready {
		b.progress.Phase = "recovering"
	}
	if err == nil && ready && b.progress.Phase == "recovering" {
		if b.state.Status == "published" {
			b.progress.Phase = "complete"
		} else if b.state.LastError != "" {
			b.progress.Phase = "failed"
		} else {
			b.progress.Phase = "interrupted"
		}
	}
	b.mu.Unlock()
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
		current, err := powerState(ctx, b.panel)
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

func (b *Backup) recoverServer(parent context.Context) error {
	if !b.state.RestartNeeded {
		return nil
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	defer cancel()
	current, err := powerState(ctx, b.panel)
	if err != nil {
		return fmt.Errorf("restart server: read power state: %w", err)
	}
	if current == "running" {
		if err = b.wait(ctx, 25*time.Second); err != nil {
			return fmt.Errorf("restart server: confirm running: %w", err)
		}
		current, err = powerState(ctx, b.panel)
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
		if err = b.wait(ctx, 20*time.Second); err != nil {
			return fmt.Errorf("restart server: wait for running (last state %s): %w", current, err)
		}
		current, err = powerState(ctx, b.panel)
		if err != nil {
			return fmt.Errorf("restart server: read power state: %w", err)
		}
	}
	b.state.RestartNeeded = false
	return saveBackupState(b.c, b.state)
}

func (b *Backup) cleanup(ctx context.Context) (bool, error) {
	if b.state.BackupID == "" && b.state.BackupName != "" {
		for page := 1; ; page++ {
			if page > 100 {
				return false, errors.New("backup list is too large")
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
				return false, err
			}
			if result.Data == nil || result.Meta.Pagination.TotalPages < 1 {
				return false, errors.New("invalid backup reconciliation response")
			}
			for _, item := range result.Data {
				if item.Attributes.Name == b.state.BackupName {
					b.state.BackupID = item.Attributes.UUID
					if !uuidPattern.MatchString(b.state.BackupID) {
						return false, errors.New("invalid reconciled backup ID")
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
			return false, err
		}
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
	current, err := powerState(ctx, b.panel)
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
	for i, warning := range []struct {
		remaining          time.Duration
		minecraft, discord string
	}{
		{15 * time.Minute, "§6⚠ Restart in 15 minutes!", "The server will restart in 15 minutes!"},
		{5 * time.Minute, "§e⚠ Restart in 5 minutes!", "The server will restart in 5 minutes!"},
		{0, "§e⚠ Server Restarting!", "The server is now restarting!"},
	} {
		if immediate && warning.remaining > 0 {
			continue
		}
		if i > 0 && !immediate {
			if err := b.wait(ctx, max(time.Duration(0), shutdown.Add(-warning.remaining).Sub(b.now()))); err != nil {
				return err
			}
		}
		current, err := powerState(ctx, b.panel)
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

func (b *Backup) capture(parent context.Context, ignored string) (err error) {
	// Stop/capture gets 60% of the budget; leave 40% for Minecraft startup.
	// Recovery is independent of parent cancellation but shares this deadline.
	budget := min(b.c.OfflineTimeout, 5*time.Minute)
	deadline := time.Now().Add(budget)
	ctx, cancel := context.WithTimeout(parent, budget*3/5)
	defer cancel()
	step := "persist stop intent"
	id := make([]byte, 16)
	if _, err = rand.Read(id); err != nil {
		return err
	}
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	b.state.RestartNeeded = true
	b.state.BackupName = fmt.Sprintf("world-download-%x-%x-%x-%x-%x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16])
	b.state.Status = "capturing"
	if err = saveBackupState(b.c, b.state); err != nil {
		return err
	}
	defer func() {
		// Recovery has its own timeout and survives shutdown/capture cancellation.
		if err != nil {
			err = fmt.Errorf("capture: %s (capture limit %s, total downtime budget %s): %w", step, budget*3/5, budget, err)
		}
		phaseErr := b.phase("restarting")
		recovery, stop := context.WithDeadline(context.Background(), deadline)
		defer stop()
		recoveryErr := b.recoverServer(recovery)
		if recoveryErr != nil && recovery.Err() != nil {
			recoveryErr = fmt.Errorf("server did not return to running within downtime budget %s; recovery will keep retrying: %w", budget, recoveryErr)
		}
		err = errors.Join(err, phaseErr, recoveryErr)
	}()
	step = "request server stop"
	if err = b.panel.request(ctx, "/power", "POST", map[string]string{"signal": "stop"}, nil); err != nil {
		return err
	}
	step = "wait for server offline"
	if err = b.waitPower(ctx, "offline"); err != nil {
		return err
	}
	var created struct {
		Attributes panelBackup `json:"attributes"`
	}
	step = "create Panel backup"
	if err = b.panel.request(ctx, "/backups", "POST", map[string]string{"name": b.state.BackupName, "ignored": ignored}, &created); err != nil {
		return err
	}
	if !uuidPattern.MatchString(created.Attributes.UUID) {
		return errors.New("invalid backup identifier")
	}
	b.state.BackupID = created.Attributes.UUID
	if err = saveBackupState(b.c, b.state); err != nil {
		return err
	}
	for {
		step = "read Panel backup status"
		details, err := backupDetails(ctx, b.panel, b.state.BackupID)
		if err != nil {
			return err
		}
		step = "verify server remains offline"
		current, err := powerState(ctx, b.panel)
		if err != nil {
			return err
		}
		if current != "offline" {
			return errors.New("server started during backup capture")
		}
		if details.CompletedAt != nil {
			if !details.Successful {
				return errors.New("Pterodactyl backup failed")
			}
			return nil
		}
		step = "wait for Panel backup completion"
		if err = b.wait(ctx, 20*time.Second); err != nil {
			return err
		}
	}
}

func (b *Backup) runBackup(ctx context.Context, immediate bool) (err error) {
	zipPath := filepath.Join(b.c.Directory, "world.zip")
	defer func() {
		removeErr := removeIfPresent(zipPath)
		var cleanupErr error
		if !b.state.RestartNeeded && ctx.Err() == nil {
			cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			_, cleanupErr = b.cleanup(cleanup)
		}
		err = errors.Join(err, removeErr, cleanupErr)
	}()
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
	if err = b.phase("capturing"); err != nil {
		return err
	}
	if err = b.capture(ctx, ignored); err != nil {
		return err
	}
	b.state.Status = "publishing"
	if err = b.phase("publishing"); err != nil {
		return err
	}
	publish, cancel := context.WithTimeout(ctx, 6*time.Hour)
	defer cancel()
	if err = removeIfPresent(zipPath); err != nil {
		return err
	}
	source, err := b.panel.download(publish, b.state.BackupID)
	if err != nil {
		return err
	}
	// Close network reads immediately on cancellation as well as on return.
	stopClose := context.AfterFunc(publish, func() { source.Close() })
	defer stopClose()
	err = worldZIP(publish, source, zipPath, b.c.Folders, b.c.MaxBytes)
	closeErr := source.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = b.store.upload(publish, zipPath); err != nil {
		return err
	}
	now := b.now().UTC()
	b.state.LastSuccess = &now
	b.state.Status = "published"
	b.state.LastError = ""
	if err = b.phase("complete"); err != nil {
		return err
	}
	b.mu.Lock()
	b.progress.LastSuccess = &now
	b.progress.LastError = ""
	b.mu.Unlock()
	log.Print("[INFO] World ZIP published; latest download replaced successfully")
	return nil
}
