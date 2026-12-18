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
}

type livePanel struct {
	panelAPI
	t *testing.T
}

func (p livePanel) request(_ context.Context, route, method string, _ any, out any) error {
	reply := map[string]string{
		"GET /files/list?directory=%2F":                     `{"data":[{"attributes":{"name":"world"}}]}`,
		"GET /backups/aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa": `{"attributes":{"uuid":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","is_successful":true,"completed_at":"2026-12-13T07:05:00Z"}}`,
		"GET ":           `{"attributes":{"feature_limits":{"backups":2}}}`,
		"GET /backups":   `{"meta":{"backup_count":0}}`,
		"GET /resources": `{"attributes":{"current_state":"running"}}`,
		"POST /backups":  `{"attributes":{"uuid":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"}}`,
	}[method+" "+route]
	if reply == "" {
		p.t.Fatalf("unexpected Panel request %s %s", method, route)
	}
	return json.Unmarshal([]byte(reply), out)
}

func TestLiveNightly(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	c := Config{Enabled: true, Directory: t.TempDir(), NightlyTime: "02:00", Zone: zone, Folders: []string{"world"}}
	now := time.Date(2026, 12, 13, 6, 59, 0, 0, time.UTC)
	b := &Backup{c: c, now: func() time.Time { return now }, queue: make(chan struct{}, 1), panel: livePanel{t: t}, store: nil}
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
	restored.panel = b.panel
	restored.maintain(context.Background())
	saved, err = loadBackupState(c)
	if err != nil || saved.Status != "retained" || saved.LastSuccess != nil || len(saved.Retained) != 1 || restored.hasWork() {
		t.Fatal(saved, err)
	}
	if _, status, _ := restored.Start(true); status != 204 {
		t.Fatal("duplicate nightly")
	}
	if _, status, _ := restored.Start(false); status != 202 || restored.state.NightlyDate != "" || restored.state.LastNightlyDate != "2026-12-13" {
		t.Fatal("manual backup changed schedule")
	}
}

type rotationPanel struct {
	panelAPI
	t       *testing.T
	deleted string
}

func (p *rotationPanel) request(_ context.Context, route, method string, _ any, out any) error {
	id := route[len("/backups/"):]
	if method == "DELETE" {
		if p.deleted != "" {
			p.t.Fatal("multiple deletions")
		}
		p.deleted = id
		return nil
	}
	return json.Unmarshal([]byte(`{"attributes":{"uuid":"`+id+`","name":"world-download-`+id+`","is_successful":true,"completed_at":"2026-11-13T07:00:00Z","is_locked":`+map[bool]string{true: "true", false: "false"}[id[0] == 'b']+`}}`), out)
}

func TestRotatePanelBackups(t *testing.T) {
	const expired = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	const locked = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	const recent = "cccccccc-cccc-cccc-cccc-cccccccccccc"
	p := &rotationPanel{t: t}
	b := Backup{panel: p, state: backupState{NightlyDate: "2026-12-13", Retained: map[string]retainedBackup{
		expired: {"2026-11-13", "world-download-" + expired},
		locked:  {"2026-11-12", "world-download-" + locked},
		recent:  {"2026-11-14", "world-download-" + recent},
	}}}
	b.pruneNightlies(context.Background())
	if p.deleted != expired || len(b.state.Retained) != 2 {
		t.Fatal(p.deleted, b.state.Retained)
	}
}
