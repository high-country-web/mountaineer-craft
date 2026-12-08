package routes

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type backupProgress struct {
	Configured  bool       `json:"configured"`
	Running     bool       `json:"running"`
	Phase       string     `json:"phase"`
	StartedAt   *time.Time `json:"started_at"`
	LastSuccess *time.Time `json:"last_success"`
}

func validBackupPhase(phase string) bool {
	switch phase {
	case "idle", "recovering", "checking", "announcing", "capturing", "restarting", "publishing", "complete", "failed":
		return true
	}
	return false
}

type backupControl struct {
	endpoint string
	token    string
	client   *http.Client
}

func newBackupControl() *backupControl {
	return &backupControl{
		endpoint: strings.TrimRight(os.Getenv("WORLD_BACKUP_CONTROL_URL"), "/") + "/world-backup",
		token:    os.Getenv("WORLD_BACKUP_CONTROL_TOKEN"),
		client:   &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

func (b *backupControl) fetch(ctx context.Context, method string) (backupProgress, int, error) {
	var progress backupProgress
	if b.token == "" || b.endpoint == "/world-backup" {
		return progress, 0, errors.New("backup control not configured")
	}
	req, err := http.NewRequestWithContext(ctx, method, b.endpoint, nil)
	if err != nil {
		return progress, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+b.token)
	response, err := b.client.Do(req)
	if err != nil {
		return progress, 0, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusConflict {
		return progress, response.StatusCode, nil
	}
	expected := http.StatusOK
	if method == http.MethodPost {
		expected = http.StatusAccepted
	}
	if response.StatusCode != expected {
		return progress, 0, errors.New("backup control unavailable")
	}
	err = json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&progress)
	if err != nil || !validBackupPhase(progress.Phase) {
		return progress, 0, errors.New("invalid backup status")
	}
	return progress, response.StatusCode, nil
}

func (b *backupControl) handle(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	progress, status, err := b.fetch(c.Request.Context(), c.Request.Method)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "backup_unavailable"})
		return
	}
	if status == http.StatusConflict {
		c.JSON(status, gin.H{"error": "backup_running"})
		return
	}
	c.JSON(status, progress)
}
