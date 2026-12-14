package worker

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

var folderPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
var uuidPattern = regexp.MustCompile(`^[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}$`)

type Config struct {
	Enabled                                       bool
	Endpoint, PanelToken, ControlToken, Directory string
	Folders                                       []string
	NightlyTime                                   string
	Zone                                          *time.Location
	MaxBytes                                      int64
	Account, Bucket, Key, AccessKey, Secret       string
}

func PanelEndpoint(panel, server, token string) (string, error) {
	u, err := url.Parse(panel)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !regexp.MustCompile(`^[A-Za-z0-9]{8}$`).MatchString(server) || token == "" {
		return "", errors.New("invalid PTERODACTYL_PANEL_URL, PTERODACTYL_MINECRAFT_SERVER_ID, or PTERODACTYL_CLIENT_API_KEY")
	}
	return strings.TrimRight(u.String(), "/") + "/api/client/servers/" + server, nil
}

func LoadConfig() (Config, error) {
	return configFromEnv(func(name string) string {
		if name == "R2_WORLD_PREFIX" {
			if value, set := os.LookupEnv(name); set {
				return value
			}
			return "worlds/"
		}
		return os.Getenv(name)
	})
}

func configFromEnv(env func(string) string) (Config, error) {
	c := Config{Enabled: env("WORLD_BACKUP_ENABLED") == "true", PanelToken: strings.TrimSpace(env("PTERODACTYL_CLIENT_API_KEY")), ControlToken: env("WORLD_BACKUP_CONTROL_TOKEN")}
	dir := env("WORKER_STATE_DIR")
	if dir == "" {
		dir = "state"
	}
	c.Directory = filepath.Join(dir, "world-backup")
	if len(c.ControlToken) < 32 {
		return c, errors.New("WORLD_BACKUP_CONTROL_TOKEN must contain at least 32 characters")
	}
	// Storage scanning works even when manual backups are disabled.
	c.Endpoint, _ = PanelEndpoint(env("PTERODACTYL_PANEL_URL"), env("PTERODACTYL_MINECRAFT_SERVER_ID"), c.PanelToken)
	if !c.Enabled {
		return c, nil
	}
	if c.Endpoint == "" {
		return c, errors.New("backup requires valid PTERODACTYL_* settings")
	}
	c.Folders = strings.Split(env("WORLD_BACKUP_FOLDERS"), ",")
	seen := map[string]bool{}
	for i, folder := range c.Folders {
		folder = strings.TrimSpace(folder)
		if !folderPattern.MatchString(folder) || seen[folder] {
			return c, errors.New("WORLD_BACKUP_FOLDERS must list unique top-level world folders")
		}
		seen[folder], c.Folders[i] = true, folder
	}
	var err error
	c.NightlyTime = defaultValue(env("WORLD_BACKUP_TIME"), "02:00")
	if c.NightlyTime == "off" {
		c.NightlyTime = ""
	} else {
		t, parseErr := time.Parse("15:04", c.NightlyTime)
		if parseErr != nil || t.Format("15:04") != c.NightlyTime {
			return c, errors.New("WORLD_BACKUP_TIME must be HH:MM or off")
		}
		c.Zone, err = time.LoadLocation(defaultValue(env("WORLD_BACKUP_TIMEZONE"), "America/New_York"))
		if err != nil {
			return c, fmt.Errorf("WORLD_BACKUP_TIMEZONE: %w", err)
		}
	}
	c.MaxBytes, err = strconv.ParseInt(defaultValue(env("WORLD_BACKUP_MAX_BYTES"), "107374182400"), 10, 64)
	if err != nil || c.MaxBytes < 1024 || c.MaxBytes > 500<<30 {
		return c, errors.New("WORLD_BACKUP_MAX_BYTES must be between 1024 and 500 GiB")
	}
	c.Account, c.Bucket = env("R2_ACCOUNT_ID"), env("R2_WORLD_BUCKET")
	c.AccessKey, c.Secret = env("R2_ACCESS_KEY_ID"), env("R2_SECRET_ACCESS_KEY")
	if !regexp.MustCompile(`^[a-fA-F0-9]{32}$`).MatchString(c.Account) || !regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`).MatchString(c.Bucket) || c.AccessKey == "" || c.Secret == "" {
		return c, errors.New("invalid R2 account, bucket, or writer credentials")
	}
	prefix := strings.Trim(env("R2_WORLD_PREFIX"), "/")
	c.Key = "mountaineer-latest.zip"
	if prefix != "" {
		c.Key = prefix + "/" + c.Key
	}
	for _, part := range strings.Split(c.Key, "/") {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "\\\r\n") {
			return c, fmt.Errorf("invalid R2_WORLD_PREFIX")
		}
	}
	return c, nil
}

func defaultValue(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
