package routes

import (
	"backend/internal/worker"
	"context"
	"errors"
)

type storageControl struct{ control *backupControl }

func newStorageControl() *storageControl { return &storageControl{newBackupControl()} }
func (s *storageControl) fetch(ctx context.Context, method string) (worker.StorageScan, int, error) {
	var report worker.StorageScan
	route := "/storage"
	if method == "POST" {
		route = "/storage/scan"
	}
	status, err := s.control.fetchJSON(ctx, method, route, &report)
	if err == nil && status != 409 {
		switch report.State {
		case "idle", "running", "complete", "partial":
		default:
			return report, 0, errors.New("invalid storage worker response")
		}
		if report.Categories == nil {
			return report, 0, errors.New("invalid storage categories")
		}
	}
	return report, status, err
}
