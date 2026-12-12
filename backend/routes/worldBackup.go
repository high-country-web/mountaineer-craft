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
	LastError   string     `json:"last_error,omitempty"`
}

func validBackupPhase(phase string) bool {
	switch phase {
	case "idle", "recovering", "checking", "announcing", "capturing", "restarting", "publishing", "complete", "interrupted", "failed":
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
	endpoint := os.Getenv("WORKER_CONTROL_URL")
	if endpoint == "" {
		endpoint = os.Getenv("WORLD_BACKUP_CONTROL_URL")
	}
	return &backupControl{
		endpoint: strings.TrimRight(endpoint, "/"),
		token:    os.Getenv("WORLD_BACKUP_CONTROL_TOKEN"),
		client:   &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

func (b *backupControl) fetch(ctx context.Context, method string, immediate bool) (backupProgress, int, error) {
	var progress backupProgress
	route := "/world-backup"
	if method == http.MethodPost && immediate {
		route += "?immediate=true"
	}
	status, err := b.fetchJSON(ctx, method, route, &progress)
	if err == nil && status != http.StatusConflict && (!validBackupPhase(progress.Phase) || len(progress.LastError) > 1500) {
		return progress, 0, errors.New("invalid backup status")
	}
	return progress, status, err
}

func (b *backupControl) fetchJSON(ctx context.Context, method, route string, result any) (int, error) {
	if b.token == "" || b.endpoint == "" {
		return 0, errors.New("worker control not configured")
	}
	req, err := http.NewRequestWithContext(ctx, method, b.endpoint+route, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+b.token)
	response, err := b.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusConflict {
		return response.StatusCode, nil
	}
	expected := http.StatusOK
	if method == http.MethodPost {
		expected = http.StatusAccepted
	}
	if response.StatusCode != expected {
		return 0, errors.New("worker control unavailable")
	}
	err = json.NewDecoder(io.LimitReader(response.Body, 16384)).Decode(result)
	if err != nil {
		return 0, errors.New("invalid worker response")
	}
	return response.StatusCode, nil
}

func (b *backupControl) handle(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	immediate := c.Query("immediate")
	if c.Request.Method == http.MethodPost && immediate != "" && immediate != "true" && immediate != "false" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_backup_mode"})
		return
	}
	progress, status, err := b.fetch(c.Request.Context(), c.Request.Method, immediate == "true")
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
