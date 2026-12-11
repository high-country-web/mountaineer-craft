package worker

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

type recoveryPanel struct {
	*fakePanel
	states  []string
	starts  int
	pending bool
}

func (p *recoveryPanel) request(ctx context.Context, route, method string, body, result any) error {
	if route == "/resources" && len(p.states) > 0 {
		p.power = p.states[0]
		p.states = p.states[1:]
	}
	if route == "/power" && body.(map[string]string)["signal"] == "start" {
		p.starts++
	}
	if p.pending && method == "GET" && strings.HasPrefix(route, "/backups/") {
		return json.Unmarshal([]byte(`{"attributes":{"uuid":"11111111-1111-4111-8111-111111111111","completed_at":null}}`), result)
	}
	return p.fakePanel.request(ctx, route, method, body, result)
}

func TestRecoveryWaitsForStopAndRetriesAfterStartupFallsOffline(t *testing.T) {
	b, base, _ := prepareBackup(t)
	p := &recoveryPanel{fakePanel: base, states: []string{"stopping", "offline", "starting", "offline", "running"}}
	b.panel = p
	b.state.RestartNeeded = true
	if err := b.recoverServer(context.Background()); err != nil {
		t.Fatal(err)
	}
	if p.starts != 2 || b.state.RestartNeeded {
		t.Fatalf("starts=%d restartNeeded=%t", p.starts, b.state.RestartNeeded)
	}
	state, err := loadBackupState(b.c)
	if err != nil || state.RestartNeeded {
		t.Fatalf("recovery not persisted: %+v %v", state, err)
	}
}

func TestRecoveryTimeoutIncludesLastPowerStateAndRetainsIntent(t *testing.T) {
	b, base, _ := prepareBackup(t)
	p := &recoveryPanel{fakePanel: base, states: []string{"stopping"}}
	b.panel = p
	b.state.RestartNeeded = true
	b.wait = func(context.Context, time.Duration) error { return context.DeadlineExceeded }
	err := b.recoverServer(context.Background())
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "restart server: wait for running (last state stopping)") {
		t.Fatalf("missing recovery cause: %v", err)
	}
	if p.starts != 0 || !b.state.RestartNeeded {
		t.Fatal("started while stopping or lost recovery obligation")
	}
}

func TestCaptureTimeoutIdentifiesPendingBackupAndStillRestarts(t *testing.T) {
	b, base, store := prepareBackup(t)
	p := &recoveryPanel{fakePanel: base, pending: true}
	b.panel = p
	waits := 0
	b.wait = func(context.Context, time.Duration) error {
		waits++
		if waits == 1 {
			return context.DeadlineExceeded
		}
		return nil
	}
	err := b.capture(context.Background(), "/plugins")
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "capture: wait for Panel backup completion (capture limit 36s, total downtime budget 1m0s)") {
		t.Fatalf("missing capture cause: %v", err)
	}
	if p.power != "running" || b.state.RestartNeeded || store.uploaded || b.state.BackupID == "" {
		t.Fatal("failed capture did not preserve recovery/cleanup behavior")
	}
}

func TestCaptureReservesRestartTimeWithinSharedDowntimeBudget(t *testing.T) {
	b, base, store := prepareBackup(t)
	b.c.OfflineTimeout = 200 * time.Millisecond
	b.panel = &recoveryPanel{fakePanel: base, pending: true}
	var captureDeadline, restartDeadline time.Time
	b.wait = func(ctx context.Context, _ time.Duration) error {
		if captureDeadline.IsZero() {
			captureDeadline, _ = ctx.Deadline()
			<-ctx.Done()
			return ctx.Err()
		}
		restartDeadline, _ = ctx.Deadline()
		return nil
	}
	err := b.capture(context.Background(), "/plugins")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected abandoned capture: %v", err)
	}
	reserve := restartDeadline.Sub(captureDeadline)
	if reserve < 75*time.Millisecond || reserve > 85*time.Millisecond {
		t.Fatalf("restart did not share deadline with capture: reserve=%s", reserve)
	}
	if base.power != "running" || b.state.RestartNeeded || store.uploaded {
		t.Fatal("capture timeout failed to prioritize restart")
	}
}

func TestSharedDowntimeBudgetOverrunRetainsRecoveryIntent(t *testing.T) {
	b, base, _ := prepareBackup(t)
	b.c.OfflineTimeout = 100 * time.Millisecond
	b.panel = &recoveryPanel{fakePanel: base, pending: true}
	b.wait = func(ctx context.Context, _ time.Duration) error {
		<-ctx.Done()
		return ctx.Err()
	}
	err := b.capture(context.Background(), "/plugins")
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "server did not return to running within downtime budget") {
		t.Fatalf("missing downtime overrun: %v", err)
	}
	state, loadErr := loadBackupState(b.c)
	if loadErr != nil || !state.RestartNeeded {
		t.Fatalf("lost recovery obligation: %+v %v", state, loadErr)
	}
}
