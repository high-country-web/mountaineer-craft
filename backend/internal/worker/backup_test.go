package worker

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestNightlyRetention(t *testing.T) {
	for today, want := range map[string]string{"2026-12-13": "2026-11-13", "2027-01-01": "2026-12-01", "2024-03-31": "2024-02-29", "2026-03-31": "2026-02-28", "2026-03-01": "2026-02-01"} {
		day, err := time.Parse(time.DateOnly, today)
		if err != nil || retentionCutoff(day) != want {
			t.Errorf("%s cutoff %s, want %s", today, retentionCutoff(day), want)
		}
	}
	const prefix = "worlds/mountaineer-nightly/"
	for key, want := range map[string]bool{
		prefix + "2026-11-13.zip": true, prefix + "2026-10-31.zip": true, prefix + "2026-11-14.zip": false,
		prefix + "2026-12-13.zip": false, prefix + "2026-02-30.zip": false, prefix + "manual.zip": false,
		"worlds/mountaineer-latest.zip": false, "worlds/2026-11-13.zip": false, prefix + "2026-11-13.zip.bak": false,
	} {
		if expiredNightly(key, prefix, "2026-11-13") != want {
			t.Errorf("unexpected retention for %s", key)
		}
	}
}

type livePanel struct {
	panelAPI
	t *testing.T
}

func (p livePanel) request(_ context.Context, route, method string, _ any, out any) error {
	reply := map[string]string{
		"GET /files/list?directory=%2F": `{"data":[{"attributes":{"name":"world"}}]}`,
		"GET ":                          `{"attributes":{"feature_limits":{"backups":2}}}`,
		"GET /backups":                  `{"meta":{"backup_count":0}}`,
		"GET /resources":                `{"attributes":{"current_state":"running"}}`,
		"POST /backups":                 `{"attributes":{"uuid":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"}}`,
	}[method+" "+route]
	if reply == "" {
		p.t.Fatalf("unexpected Panel request %s %s", method, route)
	}
	return json.Unmarshal([]byte(reply), out)
}

type checkedStore struct{ archiveStore }

func (checkedStore) check(context.Context) error { return nil }

func TestLiveNightly(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	c := Config{Enabled: true, Directory: t.TempDir(), NightlyTime: "02:00", Zone: zone, Folders: []string{"world"}}
	now := time.Date(2026, 12, 13, 6, 59, 0, 0, time.UTC)
	b := &Backup{c: c, now: func() time.Time { return now }, queue: make(chan struct{}, 1), panel: livePanel{t: t}, store: checkedStore{}}
	if _, status, _ := b.Start(true); status != 204 {
		t.Fatal("early capture")
	}
	now = now.Add(time.Minute)
	if _, status, err := b.Start(true); status != 202 {
		t.Fatal(status, err)
	}
	if err := b.runBackup(context.Background()); err != nil {
		t.Fatal(err)
	}
	saved, err := loadBackupState(c)
	if err != nil || saved.RestartNeeded || saved.NightlyDate != "2026-12-13" || saved.Status != "panel_pending" {
		t.Fatal(saved, err)
	}
	restored := &Backup{c: c, state: saved, now: b.now, queue: make(chan struct{}, 1)}
	if _, status, _ := restored.Start(true); status != 204 {
		t.Fatal("duplicate nightly")
	}
	if _, status, _ := restored.Start(false); status != 202 || restored.state.NightlyDate != "" || restored.state.LastNightlyDate != "2026-12-13" {
		t.Fatal("manual backup changed schedule")
	}
}
