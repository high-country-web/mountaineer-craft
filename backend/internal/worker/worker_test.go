package worker

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func testConfig(t *testing.T) Config {
	t.Helper()
	return Config{Enabled: true, Endpoint: "https://panel.example/api/client/servers/abcd1234", PanelToken: "panel-secret", ControlToken: strings.Repeat("a", 32), Directory: filepath.Join(t.TempDir(), "world-backup"), Folders: []string{"world", "world_nether"}, OfflineTimeout: time.Minute, MaxBytes: 1 << 20, Account: strings.Repeat("a", 32), Bucket: "worlds", Key: "worlds/mountaineer-latest.zip", AccessKey: "access-secret", Secret: "storage-secret"}
}

type tarEntry struct {
	name, body string
	kind       byte
}

func archive(t *testing.T, entries []tarEntry) []byte {
	t.Helper()
	var data bytes.Buffer
	gz := gzip.NewWriter(&data)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		kind := e.kind
		if kind == 0 {
			kind = tar.TypeReg
		}
		size := int64(len(e.body))
		if kind != tar.TypeReg {
			size = 0
		}
		if err := tw.WriteHeader(&tar.Header{Name: e.name, Typeflag: kind, Size: size, Mode: 0644}); err != nil {
			t.Fatal(err)
		}
		if kind == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}
func validArchive(t *testing.T) []byte {
	return archive(t, []tarEntry{{"world/level.dat", "level", 0}, {"world/region/r.0.0.mca", "region", 0}, {"world_nether/DIM-1/region/r.0.0.mca", "nether", 0}, {"plugins/private.yml", "secret", 0}, {"world/session.lock", "lock", 0}, {"world/link", "", tar.TypeSymlink}})
}

func TestWorldZIPFiltersAndValidates(t *testing.T) {
	file := filepath.Join(t.TempDir(), "world.zip")
	if err := worldZIP(context.Background(), bytes.NewReader(validArchive(t)), file, []string{"world", "world_nether"}, 1<<20); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	if len(zr.File) != 3 {
		t.Fatalf("got %d files", len(zr.File))
	}
	for _, f := range zr.File {
		if strings.Contains(f.Name, "secret") || strings.Contains(f.Name, "plugins") || strings.Contains(f.Name, "session.lock") || strings.Contains(f.Name, "link") {
			t.Fatalf("published excluded file %s", f.Name)
		}
	}
	for _, tc := range []struct {
		name    string
		entries []tarEntry
		max     int64
	}{
		{"traversal", []tarEntry{{"world/../../secret", "bad", 0}}, 1 << 20},
		{"duplicate", []tarEntry{{"world/level.dat", "x", 0}, {"world/level.dat", "y", 0}}, 1 << 20},
		{"missing dimension", []tarEntry{{"world/level.dat", "x", 0}}, 1 << 20},
		{"byte limit", []tarEntry{{"world/level.dat", strings.Repeat("a", 5000), 0}}, 1024},
	} {
		t.Run(tc.name, func(t *testing.T) {
			destination := filepath.Join(t.TempDir(), "world.zip")
			if err := worldZIP(context.Background(), bytes.NewReader(archive(t, tc.entries)), destination, []string{"world", "world_nether"}, tc.max); err == nil {
				t.Fatal("expected rejection")
			}
			if _, err := os.Stat(destination); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("invalid ZIP left behind")
			}
		})
	}
}

type fakePanel struct {
	mu                       sync.Mutex
	requests                 []string
	power                    string
	data                     []byte
	failCapture, failRestart bool
	onStop                   func()
}

func (p *fakePanel) request(ctx context.Context, route, method string, body, result any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, method+" "+route)
	var value any
	switch {
	case route == "/power":
		signal := body.(map[string]string)["signal"]
		if signal == "stop" {
			p.power = "offline"
			if p.onStop != nil {
				p.onStop()
			}
		} else {
			if p.failRestart {
				return errors.New("restart denied")
			}
			p.power = "running"
		}
		return nil
	case route == "/resources":
		value = map[string]any{"attributes": map[string]any{"current_state": p.power}}
	case route == "/command":
		return ctx.Err()
	case strings.HasPrefix(route, "/files/list"):
		value = map[string]any{"data": []any{map[string]any{"attributes": map[string]any{"name": "world", "is_file": false, "is_symlink": false}}, map[string]any{"attributes": map[string]any{"name": "world_nether", "is_file": false, "is_symlink": false}}, map[string]any{"attributes": map[string]any{"name": "plugins", "is_file": false, "is_symlink": false}}}}
	case route == "":
		value = map[string]any{"attributes": map[string]any{"feature_limits": map[string]int{"backups": 2}}}
	case route == "/backups" && method == "GET":
		value = map[string]any{"meta": map[string]int{"backup_count": 0}}
	case route == "/backups" && method == "POST":
		if p.failCapture {
			return errors.New("capture denied")
		}
		value = map[string]any{"attributes": map[string]any{"uuid": "11111111-1111-4111-8111-111111111111"}}
	case strings.HasPrefix(route, "/backups?page="):
		value = map[string]any{"data": []any{}, "meta": map[string]any{"pagination": map[string]int{"total_pages": 1}}}
	case strings.HasPrefix(route, "/backups/"):
		if method == "DELETE" {
			return nil
		}
		value = map[string]any{"attributes": map[string]any{"uuid": "11111111-1111-4111-8111-111111111111", "completed_at": time.Now().UTC(), "is_successful": true}}
	default:
		return fmt.Errorf("unexpected %s %s", method, route)
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, result)
}
func (p *fakePanel) download(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(p.data)), nil
}

type fakeStore struct {
	checked, uploaded bool
	fail              bool
}

func (s *fakeStore) check(context.Context) error {
	s.checked = true
	if s.fail {
		return errors.New("R2 denied storage-secret https://signed.example?key=private")
	}
	return nil
}
func (s *fakeStore) upload(context.Context, string) error { s.uploaded = true; return nil }

func prepareBackup(t *testing.T) (*Backup, *fakePanel, *fakeStore) {
	t.Helper()
	b, err := NewBackup(testConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	p := &fakePanel{power: "running", data: validArchive(t)}
	s := &fakeStore{}
	b.panel, b.store = p, s
	clock := time.Now()
	b.now = func() time.Time { return clock }
	b.wait = func(ctx context.Context, d time.Duration) error { clock = clock.Add(d); return ctx.Err() }
	b.maintain(context.Background())
	return b, p, s
}

func TestBackupLifecycleAndRecovery(t *testing.T) {
	b, p, s := prepareBackup(t)
	progress, status, err := b.Start(false)
	if err != nil || status != 202 || !progress.Running {
		t.Fatalf("start: %+v %d %v", progress, status, err)
	}
	if _, status, _ := b.Start(false); status != 409 {
		t.Fatal("overlapping backup accepted")
	}
	if err := b.runBackup(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if !s.checked || !s.uploaded || p.power != "running" || b.state.RestartNeeded || b.state.BackupID != "" || b.state.Status != "published" {
		t.Fatalf("unfinished successful workflow: %+v", b.state)
	}
	joined := strings.Join(p.requests, "\n")
	if strings.Count(joined, "POST /command") != 6 || !strings.Contains(joined, "DELETE /backups/") {
		t.Fatal(joined)
	}
	loaded, err := loadBackupState(b.c)
	if err != nil || loaded.LastSuccess == nil {
		t.Fatalf("publication not durable: %v", err)
	}
	if _, err = os.Stat(filepath.Join(b.c.Directory, "world.zip")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("temporary ZIP retained")
	}
}

func TestImmediateBackupSkipsCountdownAndRecovers(t *testing.T) {
	b, p, s := prepareBackup(t)
	h := Handler(b.c.ControlToken, b, NewStorageScanner(context.Background(), b.c))
	r := httptest.NewRequest("POST", "/world-backup?immediate=true", nil)
	r.Header.Set("Authorization", "Bearer "+b.c.ControlToken)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 202 {
		t.Fatal(w.Code, w.Body.String())
	}
	immediate := <-b.queue
	if !immediate {
		t.Fatal("immediate mode was lost before execution")
	}
	if _, status, _ := b.Start(true); status != 409 {
		t.Fatal("immediate mode bypassed overlap protection")
	}
	b.wait = func(ctx context.Context, d time.Duration) error {
		if d >= time.Minute {
			t.Fatalf("immediate backup waited for countdown: %s", d)
		}
		return ctx.Err()
	}
	if err := b.runBackup(context.Background(), immediate); err != nil {
		t.Fatal(err)
	}
	if strings.Count(strings.Join(p.requests, "\n"), "POST /command") != 2 {
		t.Fatal("expected only immediate Minecraft and Discord restart announcements")
	}
	if !s.uploaded || p.power != "running" || b.state.RestartNeeded {
		t.Fatal("immediate backup did not publish and recover")
	}
}

func TestImmediateBackupRetainsRecoveryGate(t *testing.T) {
	b, _, _ := prepareBackup(t)
	b.blocked = true
	if _, status, _ := b.Start(true); status != 409 {
		t.Fatal("immediate mode bypassed recovery gate")
	}
}

func TestCaptureFailureRestartsServerAndRetainsRecoveryObligation(t *testing.T) {
	for _, failRestart := range []bool{false, true} {
		t.Run(fmt.Sprint(failRestart), func(t *testing.T) {
			b, p, s := prepareBackup(t)
			p.failCapture, p.failRestart = true, failRestart
			err := b.capture(context.Background(), "/plugins")
			if err == nil || !strings.Contains(err.Error(), "capture denied") {
				t.Fatalf("lost capture cause: %v", err)
			}
			if s.uploaded {
				t.Fatal("published failed capture")
			}
			state, readErr := loadBackupState(b.c)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if state.RestartNeeded != failRestart {
				t.Fatal("restart obligation lost")
			}
			if !failRestart && p.power != "running" {
				t.Fatal("server left offline")
			}
		})
	}
}

func TestLegacyStateRecoveryAndDurableDiagnostics(t *testing.T) {
	b, p, s := prepareBackup(t)
	legacy := `{"endpoint":"` + b.c.Endpoint + `","status":"capturing","restartNeeded":true,"backupID":"11111111-1111-4111-8111-111111111111"}`
	if err := os.WriteFile(filepath.Join(b.c.Directory, "state.json"), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	restored, err := NewBackup(b.c)
	if err != nil {
		t.Fatal(err)
	}
	restored.panel, restored.store = p, s
	p.power = "offline"
	restored.wait = func(context.Context, time.Duration) error { return nil }
	if restored.Snapshot().Phase != "interrupted" {
		t.Fatal("legacy state mislabeled")
	}
	restored.maintain(context.Background())
	if p.power != "running" || restored.state.RestartNeeded || restored.state.BackupID != "" || s.uploaded {
		t.Fatal("startup did not recover without a new capture")
	}
	restored.recordFailure(errors.New("denied panel-secret storage-secret https://signed.example/path?signature=private"))
	again, err := NewBackup(b.c)
	if err != nil {
		t.Fatal(err)
	}
	detail := again.Snapshot().LastError
	if again.Snapshot().Phase != "failed" || !strings.Contains(detail, "denied") || strings.Contains(detail, "secret") || strings.Contains(detail, "signature") {
		t.Fatalf("invalid durable error %q", detail)
	}
}

func TestPreflightFailureNeverStopsMinecraft(t *testing.T) {
	b, p, s := prepareBackup(t)
	s.fail = true
	if err := b.runBackup(context.Background(), false); err == nil {
		t.Fatal("expected preflight failure")
	}
	for _, request := range p.requests {
		if request == "POST /power" {
			t.Fatal("stopped before preflight passed")
		}
	}
}

func TestWorkerAuthAndDurableAcceptance(t *testing.T) {
	b, _, _ := prepareBackup(t)
	scanner := NewStorageScanner(context.Background(), b.c)
	h := Handler(b.c.ControlToken, b, scanner)
	for _, route := range []string{"/world-backup", "/storage", "/storage/scan"} {
		r := httptest.NewRequest("POST", route, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatalf("unauthorized %s: %d", route, w.Code)
		}
	}
	r := httptest.NewRequest("POST", "/world-backup", nil)
	r.Header.Set("Authorization", "Bearer "+b.c.ControlToken)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 202 {
		t.Fatal(w.Code, w.Body.String())
	}
	restored, err := NewBackup(b.c)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Snapshot().Phase != "interrupted" || restored.Snapshot().StartedAt == nil {
		t.Fatal("accepted job was not durable")
	}
}

func TestWorkerDirectoryLock(t *testing.T) {
	dir := t.TempDir()
	first, err := LockDirectory(dir)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := LockDirectory(dir); err == nil {
		second.Close()
		t.Fatal("second worker acquired lock")
	}
	first.Close()
	third, err := LockDirectory(dir)
	if err != nil {
		t.Fatal("lock not released", err)
	}
	third.Close()
}

func TestStorageScanPersistsCategoriesAndCooldown(t *testing.T) {
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer panel-secret" {
			t.Error("missing auth")
		}
		var entries []map[string]any
		if r.URL.Query().Get("directory") == "/" {
			entries = []map[string]any{{"name": "world", "size": 0, "is_file": false, "is_symlink": false}}
		} else {
			entries = []map[string]any{{"name": "level.dat", "size": 42, "is_file": true, "is_symlink": false}, {"name": "link", "size": 10, "is_file": false, "is_symlink": true}}
		}
		data := []any{}
		for _, entry := range entries {
			data = append(data, map[string]any{"attributes": entry})
		}
		json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
	}))
	defer panel.Close()
	c := testConfig(t)
	c.Endpoint = panel.URL
	c.Enabled = false
	s := NewStorageScanner(context.Background(), c)
	s.interval = 0
	started, err := s.Start()
	if err != nil || !started {
		t.Fatal(err)
	}
	s.Wait()
	r := s.Snapshot()
	if r.Bytes != 42 || r.State != "partial" || r.Skipped != 1 || len(r.Categories) != 1 || r.Categories[0].Name != "Other world data" {
		t.Fatalf("wrong report %+v", r)
	}
	restored := NewStorageScanner(context.Background(), c)
	if restored.Snapshot().Bytes != 42 {
		t.Fatal("cached report lost")
	}
	if started, _ = restored.Start(); started {
		t.Fatal("cooldown lost on restart")
	}
}

func TestConfigSupportsStorageWithoutBackupAndPreservesRootPrefix(t *testing.T) {
	env := map[string]string{"WORLD_BACKUP_CONTROL_TOKEN": strings.Repeat("a", 32), "PTERODACTYL_PANEL_URL": "https://panel.example", "PTERODACTYL_MINECRAFT_SERVER_ID": "abcd1234", "PTERODACTYL_CLIENT_API_KEY": "panel-secret"}
	read := func(name string) string { return env[name] }
	c, err := configFromEnv(read)
	if err != nil || c.Enabled || c.Endpoint == "" {
		t.Fatalf("storage-only config: %+v %v", c, err)
	}
	env["WORLD_BACKUP_ENABLED"] = "true"
	env["WORLD_BACKUP_FOLDERS"] = "world,world_nether"
	env["R2_ACCOUNT_ID"] = strings.Repeat("a", 32)
	env["R2_WORLD_BUCKET"] = "worlds"
	env["R2_ACCESS_KEY_ID"] = "access"
	env["R2_SECRET_ACCESS_KEY"] = "secret"
	c, err = configFromEnv(read)
	if err != nil || c.Key != "mountaineer-latest.zip" {
		t.Fatalf("explicit empty prefix changed object key: %s %v", c.Key, err)
	}
	for _, value := range []string{"", "5", "15", "30", "120", "1"} {
		env["WORLD_BACKUP_OFFLINE_MINUTES"] = value
		c, err = configFromEnv(read)
		want := 5 * time.Minute
		if value == "1" {
			want = time.Minute
		}
		if err != nil || c.OfflineTimeout != want {
			t.Fatalf("offline budget %q: got %s, want %s: %v", value, c.OfflineTimeout, want, err)
		}
	}
	env["WORLD_BACKUP_FOLDERS"] = "world,../private"
	if _, err = configFromEnv(read); err == nil {
		t.Fatal("unsafe world root accepted")
	}
}

type gatedStore struct{ entered, release chan struct{} }

func (s *gatedStore) check(ctx context.Context) error {
	close(s.entered)
	select {
	case <-s.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (s *gatedStore) upload(context.Context, string) error { return nil }

func TestAcceptedBackupContinuesAfterRequestDisconnects(t *testing.T) {
	b, _, _ := prepareBackup(t)
	store := &gatedStore{entered: make(chan struct{}), release: make(chan struct{})}
	b.store = store
	b.busy = true // Startup owns the state until its recovery pass is done.
	root, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); b.Run(root) }()
	defer func() { cancel(); <-done }()
	await := func(ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for !ready() {
			if time.Now().After(deadline) {
				t.Fatal("worker did not reach expected state")
			}
			time.Sleep(time.Millisecond)
		}
	}
	await(func() bool { return !b.Snapshot().Running })
	requestCtx, disconnect := context.WithCancel(context.Background())
	defer disconnect()
	r := httptest.NewRequest("POST", "/world-backup", nil).WithContext(requestCtx)
	r.Header.Set("Authorization", "Bearer "+b.c.ControlToken)
	w := httptest.NewRecorder()
	Handler(b.c.ControlToken, b, NewStorageScanner(root, b.c)).ServeHTTP(w, r)
	if w.Code != 202 {
		t.Fatal(w.Code, w.Body.String())
	}
	select {
	case <-store.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not consume accepted job")
	}
	disconnect()
	close(store.release)
	await(func() bool { p := b.Snapshot(); return !p.Running && p.Phase == "complete" })
	if b.Snapshot().LastSuccess == nil {
		t.Fatal("request cancellation stopped publication")
	}
}
