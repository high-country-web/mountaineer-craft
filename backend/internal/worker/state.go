package worker

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Legacy field names deliberately match the bot's recovery file.
type backupState struct {
	Retained        map[string]retainedBackup `json:"retained,omitempty"`
	NightlyDate     string                    `json:"nightlyDate,omitempty"`
	LastNightlyDate string                    `json:"lastNightlyDate,omitempty"`
	Endpoint        string                    `json:"endpoint"`
	RestartNeeded   bool                      `json:"restartNeeded,omitempty"`
	BackupID        string                    `json:"backupID,omitempty"`
	BackupName      string                    `json:"backupName,omitempty"`
	LastSuccess     *time.Time                `json:"lastSuccess,omitempty"`
	StartedAt       *time.Time                `json:"startedAt,omitempty"`
	Status          string                    `json:"status,omitempty"`
	Phase           string                    `json:"phase,omitempty"`
	LastError       string                    `json:"lastError,omitempty"`
	Details         BackupDetails             `json:"details,omitempty"`
}

func loadBackupState(c Config) (backupState, error) {
	s := backupState{Endpoint: c.Endpoint}
	data, err := os.ReadFile(filepath.Join(c.Directory, "state.json"))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("read recovery state: %w", err)
	}
	if err = json.Unmarshal(data, &s); err != nil {
		return s, fmt.Errorf("decode recovery state: %w", err)
	}
	if s.Endpoint != c.Endpoint || (s.BackupID != "" && !uuidPattern.MatchString(s.BackupID)) || (s.BackupName != "" && (!stringsBackupName(s.BackupName))) {
		return s, errors.New("invalid recovery state or changed server identity; preserve the file and restore the original settings")
	}
	return s, nil
}

func stringsBackupName(name string) bool {
	return len(name) == len("world-download-")+36 && name[:15] == "world-download-" && uuidPattern.MatchString(name[15:])
}

func writeJSON(file string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(file), ".state-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(append(data, '\n')); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(tmp, file); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(file))
}

func saveBackupState(c Config, s backupState) error {
	return writeJSON(filepath.Join(c.Directory, "state.json"), s)
}
